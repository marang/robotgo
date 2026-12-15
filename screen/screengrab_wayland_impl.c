// go:build ignore
//  +build ignore

#define _GNU_SOURCE
// This file is included from screengrab_c.h, which provides necessary
// declarations. It implements Wayland screen capture via the wlr-screencopy
// protocol without relying on external utilities.

#include "../linux-dmabuf-unstable-v1-client-protocol.h"
#include "../wlr-screencopy-unstable-v1-client-protocol.h"
#include "../xdg-output-unstable-v1-client-protocol.h"
#include <errno.h>
#include <fcntl.h>
#include <gbm.h>
#include <drm_fourcc.h>
#include <xf86drm.h>
#include <limits.h>
#include <poll.h>
#include <pthread.h>
#include <stdint.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/sysmacros.h>
#include <unistd.h>
#include <time.h>
#include <wayland-client.h>

#ifndef MFD_CLOEXEC
#define MFD_CLOEXEC 0x0001
#endif

#define WAYLAND_BACKEND_DMABUF 0
#define WAYLAND_BACKEND_WL_SHM 1

static int robotgo_memfd_create(const char *name, unsigned int flags) {
#ifdef SYS_memfd_create
  return (int)syscall(SYS_memfd_create, name, flags);
#else
  (void)name;
  (void)flags;
  errno = ENOSYS;
  return -1;
#endif
}

#if defined(IS_LINUX)

static inline int screencopy_pixel_to_bitmap_bgra(uint8_t *dst,
                                                  const uint8_t *src,
                                                  uint32_t format,
                                                  int using_dmabuf) {
  const uint32_t argb =
      using_dmabuf ? DRM_FORMAT_ARGB8888 : WL_SHM_FORMAT_ARGB8888;
  const uint32_t xrgb =
      using_dmabuf ? DRM_FORMAT_XRGB8888 : WL_SHM_FORMAT_XRGB8888;
  const uint32_t abgr =
      using_dmabuf ? DRM_FORMAT_ABGR8888 : WL_SHM_FORMAT_ABGR8888;
  const uint32_t xbgr =
      using_dmabuf ? DRM_FORMAT_XBGR8888 : WL_SHM_FORMAT_XBGR8888;

  if (format == argb) {
    dst[0] = src[0];
    dst[1] = src[1];
    dst[2] = src[2];
    dst[3] = src[3];
    return 1;
  }
  if (format == xrgb) {
    dst[0] = src[0];
    dst[1] = src[1];
    dst[2] = src[2];
    dst[3] = 0xff;
    return 1;
  }
  if (format == abgr) {
    dst[0] = src[2];
    dst[1] = src[1];
    dst[2] = src[0];
    dst[3] = src[3];
    return 1;
  }
  if (format == xbgr) {
    dst[0] = src[2];
    dst[1] = src[1];
    dst[2] = src[0];
    dst[3] = 0xff;
    return 1;
  }
  return 0;
}

#if defined(ROBOTGO_WAYLAND_TEST)
int robotgo_wayland_pixel_to_bitmap_bgra(uint8_t *dst, const uint8_t *src,
                                         uint32_t format, int using_dmabuf) {
  return screencopy_pixel_to_bitmap_bgra(dst, src, format, using_dmabuf);
}
#endif

static inline size_t screencopy_pixel_offset(int height, int stride,
                                             int x, int y, uint32_t flags) {
  // Invert the full buffer row after logical cropping, not the cropped image.
  int row = (flags & ZWLR_SCREENCOPY_FRAME_V1_FLAGS_Y_INVERT) != 0 ? height - 1 - y : y;
  return (size_t)row * (size_t)stride + (size_t)x * 4;
}

#if defined(ROBOTGO_WAYLAND_TEST)
int robotgo_wayland_buffer_pixel_to_bitmap_bgra(uint8_t *dst, const uint8_t *src,
                                                uint32_t format, int using_dmabuf,
                                                int height, int stride, int x,
                                                int y, uint32_t flags) {
  return screencopy_pixel_to_bitmap_bgra(
      dst, src + screencopy_pixel_offset(height, stride, x, y, flags),
      format, using_dmabuf);
}
#endif

static int screencopy_pixel_format_supported(uint32_t format,
                                             int using_dmabuf) {
  uint8_t src[4] = {0};
  uint8_t dst[4];
  return screencopy_pixel_to_bitmap_bgra(dst, src, format, using_dmabuf);
}

// Validate compositor/GBM metadata before signed API conversions or allocation.
static int screencopy_buffer_layout(uint32_t width, uint32_t height,
                                    uint32_t stride, size_t limit, size_t *size) {
  if (width == 0 || width > INT_MAX / 4 || height == 0 || height > INT_MAX ||
      stride > INT_MAX || stride < width * 4 || height > limit / stride) {
    return 0;
  }
  *size = (size_t)stride * height;
  return 1;
}

#if defined(ROBOTGO_WAYLAND_TEST)
int robotgo_wayland_buffer_layout(uint32_t width, uint32_t height,
                                  uint32_t stride, size_t limit, size_t *size) {
  return screencopy_buffer_layout(width, height, stride, limit, size);
}
#endif

struct fm_entry {
  uint32_t format;
  uint32_t pad;
  uint64_t modifier;
};

struct format_modifier {
  uint32_t format;
  uint64_t modifier;
};

struct feedback {
  struct zwp_linux_dmabuf_feedback_v1 *fb;
  dev_t main_dev;
  struct fm_entry *table;
  size_t table_count;
  int tranche_main;
  struct format_modifier *mods;
  size_t mods_len;
  size_t mods_cap;
};

struct output {
  struct wl_list link;
  struct wl_output *wl_output;
  struct zxdg_output_v1 *xdg_output;
  int32_t x;
  int32_t y;
  int32_t logical_x;
  int32_t logical_y;
  int32_t logical_w;
  int32_t logical_h;
  int32_t mode_w;
  int32_t mode_h;
  int32_t transform;
  int32_t scale;
  int has_mode;
  int has_logical_pos;
  int has_logical_size;
  uint32_t name;
};

struct int_rect {
  int x;
  int y;
  int w;
  int h;
};

static void output_logical_size(const struct output *out, int *lw, int *lh) {
  if (out->has_logical_size && out->logical_w > 0 && out->logical_h > 0) {
    if (lw) {
      *lw = out->logical_w;
    }
    if (lh) {
      *lh = out->logical_h;
    }
    return;
  }

  int s = out->scale > 0 ? out->scale : 1;
  int w = out->mode_w > 0 ? out->mode_w / s : 0;
  int h = out->mode_h > 0 ? out->mode_h / s : 0;

  switch (out->transform) {
  case WL_OUTPUT_TRANSFORM_90:
  case WL_OUTPUT_TRANSFORM_270:
  case WL_OUTPUT_TRANSFORM_FLIPPED_90:
  case WL_OUTPUT_TRANSFORM_FLIPPED_270: {
    int t = w;
    w = h;
    h = t;
    break;
  }
  default:
    break;
  }

  if (lw) {
    *lw = w;
  }
  if (lh) {
    *lh = h;
  }
}

static void output_logical_origin(const struct output *out, int *ox, int *oy) {
  if (out->has_logical_pos) {
    if (ox) {
      *ox = out->logical_x;
    }
    if (oy) {
      *oy = out->logical_y;
    }
    return;
  }
  if (ox) {
    *ox = out->x;
  }
  if (oy) {
    *oy = out->y;
  }
}

struct output_ref {
  struct output *output;
  int x;
  int y;
  int w;
  int h;
  int primary;
};

static int compare_output_refs(const void *left, const void *right) {
  const struct output_ref *a = left;
  const struct output_ref *b = right;
  if (a->primary != b->primary) {
    return b->primary - a->primary;
  }
  if (a->y != b->y) {
    return a->y < b->y ? -1 : 1;
  }
  if (a->x != b->x) {
    return a->x < b->x ? -1 : 1;
  }
  if (a->output->name != b->output->name) {
    return a->output->name < b->output->name ? -1 : 1;
  }
  return 0;
}

static struct output *output_by_stable_index(struct wl_list *outputs,
                                             int display_id) {
  if (!outputs || display_id < 0) {
    return NULL;
  }

  int capacity = 0;
  struct output *it;
  wl_list_for_each(it, outputs, link) {
    capacity++;
  }
  if (capacity <= 0) {
    return NULL;
  }

  struct output_ref *refs = calloc((size_t)capacity, sizeof(*refs));
  if (!refs) {
    return NULL;
  }
  int count = 0;
  wl_list_for_each(it, outputs, link) {
    int x = 0;
    int y = 0;
    int w = 0;
    int h = 0;
    output_logical_origin(it, &x, &y);
    output_logical_size(it, &w, &h);
    long long right = (long long)x + w;
    long long bottom = (long long)y + h;
    if (w <= 0 || h <= 0 ||
        right > INT_MAX || right < INT_MIN ||
        bottom > INT_MAX || bottom < INT_MIN) {
      continue;
    }
    refs[count].output = it;
    refs[count].x = x;
    refs[count].y = y;
    refs[count].w = w;
    refs[count].h = h;
    refs[count].primary =
        x <= 0 && right > 0 && y <= 0 && bottom > 0;
    count++;
  }
  if (display_id >= count) {
    free(refs);
    return NULL;
  }

  qsort(refs, (size_t)count, sizeof(*refs), compare_output_refs);
  struct output *selected = refs[display_id].output;
  free(refs);
  return selected;
}

static long long rect_intersection_area(struct int_rect a, struct int_rect b) {
  int x1 = a.x > b.x ? a.x : b.x;
  int y1 = a.y > b.y ? a.y : b.y;
  long long x2a = (long long)a.x + (long long)a.w;
  long long y2a = (long long)a.y + (long long)a.h;
  long long x2b = (long long)b.x + (long long)b.w;
  long long y2b = (long long)b.y + (long long)b.h;
  long long x2 = x2a < x2b ? x2a : x2b;
  long long y2 = y2a < y2b ? y2a : y2b;
  if (x2 <= x1 || y2 <= y1) {
    return 0;
  }
  return (x2 - x1) * (y2 - y1);
}

static int rect_candidate_is_better(struct int_rect request,
                                    struct int_rect candidate,
                                    long long best_area,
                                    long long *candidate_area) {
  long long area = rect_intersection_area(request, candidate);
  if (candidate_area) {
    *candidate_area = area;
  }
  return area > best_area;
}

static int scale_floor_coord(int value, int extent, int logical_extent) {
  return (int)(((long long)value * (long long)extent) /
               (long long)logical_extent);
}

static int scale_ceil_coord(int value, int extent, int logical_extent) {
  long long product = (long long)value * (long long)extent;
  return (int)((product + (long long)logical_extent - 1) /
               (long long)logical_extent);
}

static int transform_is_rotated(int32_t transform) {
  return transform == WL_OUTPUT_TRANSFORM_90 ||
         transform == WL_OUTPUT_TRANSFORM_270 ||
         transform == WL_OUTPUT_TRANSFORM_FLIPPED_90 ||
         transform == WL_OUTPUT_TRANSFORM_FLIPPED_270;
}

static void map_logical_rect_to_buffer(const struct output *out, int cap_w, int cap_h,
                                       int logical_w, int logical_h, int *x, int *y,
                                       int *w, int *h) {
  if (!out || !x || !y || !w || !h || cap_w <= 0 || cap_h <= 0 ||
      logical_w <= 0 || logical_h <= 0) {
    return;
  }

  int lx = *x;
  int ly = *y;
  int lw = *w;
  int lh = *h;
  long long x2_long = (lw <= 0) ? logical_w : (long long)lx + (long long)lw;
  long long y2_long = (lh <= 0) ? logical_h : (long long)ly + (long long)lh;
  if (lx < 0) {
    lx = 0;
  }
  if (ly < 0) {
    ly = 0;
  }

  int x2 = x2_long > INT_MAX ? INT_MAX : (int)x2_long;
  int y2 = y2_long > INT_MAX ? INT_MAX : (int)y2_long;
  if (x2 > logical_w) {
    x2 = logical_w;
  }
  if (y2 > logical_h) {
    y2 = logical_h;
  }
  if (lx > logical_w) {
    lx = logical_w;
  }
  if (ly > logical_h) {
    ly = logical_h;
  }
  if (x2 < lx) {
    x2 = lx;
  }
  if (y2 < ly) {
    y2 = ly;
  }

  long long direct_err = llabs((long long)cap_w * (long long)logical_h -
                               (long long)cap_h * (long long)logical_w);
  long long swapped_err = llabs((long long)cap_w * (long long)logical_w -
                                (long long)cap_h * (long long)logical_h);
  int use_transform = 0;
  if (out->transform != WL_OUTPUT_TRANSFORM_NORMAL) {
    if (transform_is_rotated(out->transform)) {
      use_transform = swapped_err <= direct_err;
    } else {
      use_transform = 1;
    }
  }

  if (!use_transform) {
    int bx1 = scale_floor_coord(lx, cap_w, logical_w);
    int by1 = scale_floor_coord(ly, cap_h, logical_h);
    int bx2 = scale_ceil_coord(x2, cap_w, logical_w);
    int by2 = scale_ceil_coord(y2, cap_h, logical_h);
    if (bx1 < 0) bx1 = 0;
    if (by1 < 0) by1 = 0;
    if (bx2 > cap_w) bx2 = cap_w;
    if (by2 > cap_h) by2 = cap_h;
    if (bx2 < bx1) bx2 = bx1;
    if (by2 < by1) by2 = by1;
    *x = bx1;
    *y = by1;
    *w = bx2 - bx1;
    *h = by2 - by1;
    return;
  }

  int tx1 = lx, tx2 = x2, tx_extent = logical_w;
  int ty1 = ly, ty2 = y2, ty_extent = logical_h;
  switch (out->transform) {
  case WL_OUTPUT_TRANSFORM_90:
    tx1 = ly;
    tx2 = y2;
    tx_extent = logical_h;
    ty1 = logical_w - x2;
    ty2 = logical_w - lx;
    ty_extent = logical_w;
    break;
  case WL_OUTPUT_TRANSFORM_180:
    tx1 = logical_w - x2;
    tx2 = logical_w - lx;
    ty1 = logical_h - y2;
    ty2 = logical_h - ly;
    break;
  case WL_OUTPUT_TRANSFORM_270:
    tx1 = logical_h - y2;
    tx2 = logical_h - ly;
    tx_extent = logical_h;
    ty1 = lx;
    ty2 = x2;
    ty_extent = logical_w;
    break;
  case WL_OUTPUT_TRANSFORM_FLIPPED:
    tx1 = logical_w - x2;
    tx2 = logical_w - lx;
    break;
  case WL_OUTPUT_TRANSFORM_FLIPPED_90:
    tx1 = ly;
    tx2 = y2;
    tx_extent = logical_h;
    ty1 = lx;
    ty2 = x2;
    ty_extent = logical_w;
    break;
  case WL_OUTPUT_TRANSFORM_FLIPPED_180:
    ty1 = logical_h - y2;
    ty2 = logical_h - ly;
    break;
  case WL_OUTPUT_TRANSFORM_FLIPPED_270:
    tx1 = logical_h - y2;
    tx2 = logical_h - ly;
    tx_extent = logical_h;
    ty1 = logical_w - x2;
    ty2 = logical_w - lx;
    ty_extent = logical_w;
    break;
  case WL_OUTPUT_TRANSFORM_NORMAL:
  default:
    break;
  }

  int bx1 = scale_floor_coord(tx1, cap_w, tx_extent);
  int by1 = scale_floor_coord(ty1, cap_h, ty_extent);
  int bx2 = scale_ceil_coord(tx2, cap_w, tx_extent);
  int by2 = scale_ceil_coord(ty2, cap_h, ty_extent);

  if (bx1 < 0) bx1 = 0;
  if (by1 < 0) by1 = 0;
  if (bx2 > cap_w) bx2 = cap_w;
  if (by2 > cap_h) by2 = cap_h;
  if (bx2 < bx1) bx2 = bx1;
  if (by2 < by1) by2 = by1;

  *x = bx1;
  *y = by1;
  *w = bx2 - bx1;
  *h = by2 - by1;
}

#ifdef ROBOTGO_WAYLAND_TEST
void robotgo_wayland_map_logical_rect_for_test(int cap_w, int cap_h,
                                                int logical_w, int logical_h,
                                                int transform, int *x, int *y,
                                                int *w, int *h) {
  struct output out = {0};
  out.transform = transform;
  map_logical_rect_to_buffer(&out, cap_w, cap_h, logical_w, logical_h, x, y,
                             w, h);
}

int robotgo_wayland_select_output_rect_for_test(int req_x, int req_y,
                                                 int req_w, int req_h,
                                                 const int *rects,
                                                 int rect_count) {
  if (!rects || rect_count <= 0) {
    return -1;
  }
  struct int_rect request = {req_x, req_y, req_w, req_h};
  long long best_area = -1;
  int best_index = -1;
  for (int index = 0; index < rect_count; index++) {
    struct int_rect candidate = {rects[index * 4], rects[index * 4 + 1],
                                 rects[index * 4 + 2], rects[index * 4 + 3]};
    long long area = 0;
    if (rect_candidate_is_better(request, candidate, best_area, &area)) {
      best_area = area;
      best_index = index;
    }
  }
  return best_index;
}

int robotgo_wayland_stable_output_name_for_test(const int *values,
                                                 int output_count,
                                                 int display_id) {
  if (!values || output_count <= 0) {
    return -1;
  }
  struct wl_list outputs;
  wl_list_init(&outputs);
  for (int i = 0; i < output_count; i++) {
    const int *value = &values[i * 5];
    struct output *out = calloc(1, sizeof(*out));
    if (!out) {
      struct output *item, *tmp;
      wl_list_for_each_safe(item, tmp, &outputs, link) {
        wl_list_remove(&item->link);
        free(item);
      }
      return -1;
    }
    out->logical_x = value[0];
    out->logical_y = value[1];
    out->logical_w = value[2];
    out->logical_h = value[3];
    out->has_logical_pos = 1;
    out->has_logical_size = 1;
    out->name = (uint32_t)value[4];
    wl_list_insert(outputs.prev, &out->link);
  }

  struct output *selected = output_by_stable_index(&outputs, display_id);
  int result = selected ? (int)selected->name : -1;
  struct output *out, *tmp;
  wl_list_for_each_safe(out, tmp, &outputs, link) {
    wl_list_remove(&out->link);
    free(out);
  }
  return result;
}
#endif

static void output_geometry(void *data, struct wl_output *output, int32_t x,
                            int32_t y, int32_t physical_width,
                            int32_t physical_height, int32_t subpixel,
                            const char *make, const char *model,
                            int32_t transform) {
  (void)output;
  (void)physical_width;
  (void)physical_height;
  (void)subpixel;
  (void)make;
  (void)model;
  (void)transform;
  struct output *out = data;
  out->x = x;
  out->y = y;
  out->transform = transform;
}

static void output_mode(void *data, struct wl_output *output, uint32_t flags,
                        int32_t width, int32_t height, int32_t refresh) {
  (void)output;
  (void)refresh;
  struct output *out = data;
  if (flags & WL_OUTPUT_MODE_CURRENT) {
    out->mode_w = width;
    out->mode_h = height;
    out->has_mode = 1;
  }
}

static void output_done(void *data, struct wl_output *output) {
  (void)data;
  (void)output;
}

static void output_scale(void *data, struct wl_output *output, int32_t factor) {
  (void)output;
  struct output *out = data;
  if (factor > 0) {
    out->scale = factor;
  }
}

static const struct wl_output_listener output_listener = {
    .geometry = output_geometry,
    .mode = output_mode,
    .done = output_done,
    .scale = output_scale,
};

static void xdg_output_logical_position(void *data, struct zxdg_output_v1 *zxdg_output_v1,
                                        int32_t x, int32_t y) {
  (void)zxdg_output_v1;
  struct output *out = data;
  out->logical_x = x;
  out->logical_y = y;
  out->has_logical_pos = 1;
}

static void xdg_output_logical_size(void *data, struct zxdg_output_v1 *zxdg_output_v1,
                                    int32_t width, int32_t height) {
  (void)zxdg_output_v1;
  struct output *out = data;
  out->logical_w = width;
  out->logical_h = height;
  out->has_logical_size = 1;
}

static void xdg_output_done(void *data, struct zxdg_output_v1 *zxdg_output_v1) {
  (void)data;
  (void)zxdg_output_v1;
}

static void xdg_output_name(void *data, struct zxdg_output_v1 *zxdg_output_v1,
                            const char *name) {
  (void)data;
  (void)zxdg_output_v1;
  (void)name;
}

static void xdg_output_description(void *data, struct zxdg_output_v1 *zxdg_output_v1,
                                   const char *description) {
  (void)data;
  (void)zxdg_output_v1;
  (void)description;
}

static const struct zxdg_output_v1_listener xdg_output_listener = {
    .logical_position = xdg_output_logical_position,
    .logical_size = xdg_output_logical_size,
    .done = xdg_output_done,
    .name = xdg_output_name,
    .description = xdg_output_description,
};

int drm_find_render_node(dev_t dev) {
  int count = drmGetDevices2(0, NULL, 0);
  if (count <= 0) {
    return -1;
  }
  drmDevicePtr *devs = calloc((size_t)count, sizeof(*devs));
  if (!devs) {
    return -1;
  }
  count = drmGetDevices2(0, devs, count);
  if (count < 0) {
    free(devs);
    return -1;
  }
  int fd = -1;
  for (int i = 0; i < count; ++i) {
    drmDevicePtr d = devs[i];
    if (!d) continue;
    if (!(d->available_nodes & (1 << DRM_NODE_RENDER)) || !d->nodes[DRM_NODE_RENDER]) {
      continue;
    }
    struct stat st;
    if (stat(d->nodes[DRM_NODE_RENDER], &st) == 0) {
      if (major(st.st_rdev) == major(dev) && minor(st.st_rdev) == minor(dev)) {
        fd = open(d->nodes[DRM_NODE_RENDER], O_RDWR | O_CLOEXEC);
        break;
      }
    }
  }
  for (int i = 0; i < count; ++i) {
    drmFreeDevice(&devs[i]);
  }
  free(devs);
  return fd;
}

static void robotgo_secure_zero(void *ptr, size_t len) {
  if (!ptr || len == 0) {
    return;
  }
  explicit_bzero(ptr, len);
}

struct wl_endpoint_id {
  char runtime_dir[PATH_MAX];
  char wayland_display[PATH_MAX];
  int has_stat;
  dev_t dev;
  ino_t ino;
};

struct persistent_wl_client {
  int connected;
  struct wl_endpoint_id endpoint;
  struct wl_display *display;
  struct wl_registry *registry;
  struct wl_shm *shm;
  struct zwp_linux_dmabuf_v1 *dmabuf;
  struct zxdg_output_manager_v1 *xdg_output_manager;
  struct zwlr_screencopy_manager_v1 *manager;
  struct feedback fb;
  int fb_queried;
  int dmabuf_unavailable;
  struct wl_list outputs;
  int invalidated;

  struct wl_buffer *shm_buffer;
  void *shm_data;
  size_t shm_size;
  int shm_width;
  int shm_height;
  int shm_stride;
  uint32_t shm_format;
};

struct capture {
  struct persistent_wl_client *client;
  struct zwlr_screencopy_frame_v1 *frame;
  struct wl_buffer *buffer;
  int borrowed_shm;
  struct gbm_device *gbm;
  struct gbm_bo *bo;
  void *map_data;
  int drm_fd;
  void *data;
  size_t data_size;
  int width;
  int height;
  int stride;
  int done;
  int failed;
  int using_dmabuf;
  int backend;
  uint32_t format;
  uint32_t flags;
  int err_code;
};

static _Atomic uint32_t robotgo_last_screencopy_version = 0;
static pthread_mutex_t robotgo_wl_capture_mu = PTHREAD_MUTEX_INITIALIZER;
static struct persistent_wl_client robotgo_wl_client = {0};

static void attach_xdg_output(struct persistent_wl_client *client,
                              struct output *out) {
  if (!client || !out || !client->xdg_output_manager || !out->wl_output ||
      out->xdg_output) {
    return;
  }
  out->xdg_output = zxdg_output_manager_v1_get_xdg_output(
      client->xdg_output_manager, out->wl_output);
  if (out->xdg_output) {
    zxdg_output_v1_add_listener(out->xdg_output, &xdg_output_listener, out);
  }
}

static void registry_global(void *data, struct wl_registry *registry,
                            uint32_t name, const char *interface,
                            uint32_t version) {
  struct persistent_wl_client *client = data;
  if (client->connected) {
    // Hotplugged output or global announcement on an already-connected
    // persistent client: mark invalidated so the next call reconnects cleanly
    // and roundtrips fresh geometry without leaking duplicate proxies.
    client->invalidated = 1;
    return;
  }
  if (strcmp(interface, wl_shm_interface.name) == 0) {
    client->shm = wl_registry_bind(registry, name, &wl_shm_interface, 1);
  } else if (strcmp(interface, zwlr_screencopy_manager_v1_interface.name) ==
             0) {
    uint32_t ver = version > 3 ? 3 : version;
    if (ver > 1 && client->shm == NULL) {
      ver = 1;
    }
    client->manager = wl_registry_bind(
        registry, name, &zwlr_screencopy_manager_v1_interface, ver);
  } else if (strcmp(interface, zwp_linux_dmabuf_v1_interface.name) == 0) {
    uint32_t ver = version > 4 ? 4 : version;
    client->dmabuf =
        wl_registry_bind(registry, name, &zwp_linux_dmabuf_v1_interface, ver);
  } else if (strcmp(interface, zxdg_output_manager_v1_interface.name) == 0) {
    uint32_t ver = version > 3 ? 3 : version;
    client->xdg_output_manager = wl_registry_bind(
        registry, name, &zxdg_output_manager_v1_interface, ver);
    if (client->xdg_output_manager) {
      struct output *it;
      wl_list_for_each(it, &client->outputs, link) {
        attach_xdg_output(client, it);
      }
    }
  } else if (strcmp(interface, wl_output_interface.name) == 0) {
    struct output *out = malloc(sizeof(*out));
    if (!out) {
      return;
    }
    memset(out, 0, sizeof(*out));
    out->scale = 1;
    out->name = name;
    uint32_t ver = version > 2 ? 2 : version;
    out->wl_output = wl_registry_bind(registry, name, &wl_output_interface, ver);
    if (out->wl_output) {
      wl_output_add_listener(out->wl_output, &output_listener, out);
      attach_xdg_output(client, out);
    }
    wl_list_insert(&client->outputs, &out->link);
  }
}

static void registry_remove(void *data, struct wl_registry *registry,
                            uint32_t name) {
  (void)registry;
  (void)name;
  struct persistent_wl_client *client = data;
  if (client) {
    client->invalidated = 1;
  }
}

static const struct wl_registry_listener registry_listener = {
    .global = registry_global,
    .global_remove = registry_remove,
};

static void feedback_done(void *data, struct zwp_linux_dmabuf_feedback_v1 *fb) {
  (void)fb;
  struct persistent_wl_client *client = data;
  if (client->fb.table) {
    munmap(client->fb.table, client->fb.table_count * sizeof(struct fm_entry));
    client->fb.table = NULL;
  }
  client->fb.table_count = 0;
  if (client->fb.fb) {
    zwp_linux_dmabuf_feedback_v1_destroy(client->fb.fb);
    client->fb.fb = NULL;
  }
}

static void feedback_format_table(void *data,
                                  struct zwp_linux_dmabuf_feedback_v1 *fb,
                                  int32_t fd, uint32_t size) {
  (void)fb;
  struct persistent_wl_client *client = data;
  client->fb.table = mmap(NULL, size, PROT_READ, MAP_PRIVATE, fd, 0);
  if (client->fb.table == MAP_FAILED) {
    client->fb.table = NULL;
    client->fb.table_count = 0;
  } else {
    client->fb.table_count = size / sizeof(struct fm_entry);
  }
  close(fd);
}

static void feedback_main_device(void *data,
                                 struct zwp_linux_dmabuf_feedback_v1 *fb,
                                 struct wl_array *dev) {
  (void)fb;
  struct persistent_wl_client *client = data;
  if (dev->size >= sizeof(dev_t)) {
    client->fb.main_dev = *(dev_t *)dev->data;
  }
}

static void feedback_tranche_target_device(
    void *data, struct zwp_linux_dmabuf_feedback_v1 *fb, struct wl_array *dev) {
  (void)fb;
  struct persistent_wl_client *client = data;
  dev_t d = 0;
  if (dev->size >= sizeof(dev_t)) {
    d = *(dev_t *)dev->data;
  }
  client->fb.tranche_main = (d == client->fb.main_dev);
}

static void feedback_tranche_formats(void *data,
                                     struct zwp_linux_dmabuf_feedback_v1 *fb,
                                     struct wl_array *idxs) {
  (void)fb;
  struct persistent_wl_client *client = data;
  if (!client->fb.tranche_main || !client->fb.table)
    return;
  uint16_t *ind = idxs->data;
  size_t count = idxs->size / sizeof(uint16_t);
  for (size_t i = 0; i < count; ++i) {
    uint16_t id = ind[i];
    if (id >= client->fb.table_count)
      continue;
    struct fm_entry *e = &client->fb.table[id];
    if (client->fb.mods_len == client->fb.mods_cap) {
      size_t new_cap = client->fb.mods_cap ? client->fb.mods_cap * 2 : 4;
      struct format_modifier *tmp =
          realloc(client->fb.mods, new_cap * sizeof(*tmp));
      if (!tmp)
        continue;
      client->fb.mods = tmp;
      client->fb.mods_cap = new_cap;
    }
    client->fb.mods[client->fb.mods_len].format = e->format;
    client->fb.mods[client->fb.mods_len].modifier = e->modifier;
    client->fb.mods_len++;
  }
}

static void feedback_tranche_done(void *data,
                                  struct zwp_linux_dmabuf_feedback_v1 *fb) {
  (void)data;
  (void)fb;
}

static void feedback_tranche_flags(void *data,
                                   struct zwp_linux_dmabuf_feedback_v1 *fb,
                                   uint32_t flags) {
  (void)data;
  (void)fb;
  (void)flags;
}

static const struct zwp_linux_dmabuf_feedback_v1_listener feedback_listener = {
    .done = feedback_done,
    .format_table = feedback_format_table,
    .main_device = feedback_main_device,
    .tranche_done = feedback_tranche_done,
    .tranche_target_device = feedback_tranche_target_device,
    .tranche_formats = feedback_tranche_formats,
    .tranche_flags = feedback_tranche_flags,
};

static void persistent_wl_client_destroy_shm_locked(
    struct persistent_wl_client *client) {
  if (!client) {
    return;
  }
  if (client->shm_data) {
    robotgo_secure_zero(client->shm_data, client->shm_size);
    munmap(client->shm_data, client->shm_size);
    client->shm_data = NULL;
    client->shm_size = 0;
  }
  if (client->shm_buffer) {
    wl_buffer_destroy(client->shm_buffer);
    client->shm_buffer = NULL;
  }
  client->shm_width = 0;
  client->shm_height = 0;
  client->shm_stride = 0;
  client->shm_format = 0;
}

static void allocate_shm_buffer(struct capture *cap,
                                struct zwlr_screencopy_frame_v1 *frame) {
  size_t size = 0;
  struct persistent_wl_client *client = cap->client;
  if (!client || !client->shm ||
      !screencopy_buffer_layout(cap->width, cap->height, cap->stride, INT_MAX,
                                &size)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }

  if (client->shm_buffer && client->shm_data &&
      client->shm_size == size && client->shm_width == cap->width &&
      client->shm_height == cap->height && client->shm_stride == cap->stride &&
      client->shm_format == cap->format) {
    cap->buffer = client->shm_buffer;
    cap->data = client->shm_data;
    cap->data_size = client->shm_size;
    cap->borrowed_shm = 1;
    zwlr_screencopy_frame_v1_copy(frame, cap->buffer);
    return;
  }

  persistent_wl_client_destroy_shm_locked(client);

  int fd = robotgo_memfd_create("robotgo-wl", MFD_CLOEXEC);
  if (fd < 0) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  if (ftruncate(fd, (off_t)size) < 0) {
    close(fd);
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  void *mapped = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
  if (mapped == MAP_FAILED) {
    close(fd);
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  struct wl_shm_pool *pool = wl_shm_create_pool(client->shm, fd, (int)size);
  if (!pool) {
    munmap(mapped, size);
    close(fd);
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  struct wl_buffer *buf = wl_shm_pool_create_buffer(
      pool, 0, cap->width, cap->height, cap->stride, cap->format);
  wl_shm_pool_destroy(pool);
  close(fd);
  if (!buf) {
    munmap(mapped, size);
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }

  client->shm_buffer = buf;
  client->shm_data = mapped;
  client->shm_size = size;
  client->shm_width = cap->width;
  client->shm_height = cap->height;
  client->shm_stride = cap->stride;
  client->shm_format = cap->format;

  cap->buffer = client->shm_buffer;
  cap->data = client->shm_data;
  cap->data_size = client->shm_size;
  cap->borrowed_shm = 1;
  zwlr_screencopy_frame_v1_copy(frame, cap->buffer);
}

static void frame_buffer(void *data, struct zwlr_screencopy_frame_v1 *frame,
                         uint32_t format, uint32_t width, uint32_t height,
                         uint32_t stride) {
  struct capture *cap = data;
  if (cap->failed ||
      (cap->backend == WAYLAND_BACKEND_DMABUF && cap->client &&
       cap->client->dmabuf &&
       zwlr_screencopy_frame_v1_get_version(frame) >= 3)) {
    return;
  }
  size_t size = 0;
  if (cap->width != 0 ||
      !screencopy_buffer_layout(width, height, stride, INT_MAX, &size)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  if (!screencopy_pixel_format_supported(format, 0)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrPixelFormat;
    return;
  }
  cap->width = (int)width;
  cap->height = (int)height;
  cap->stride = (int)stride;
  cap->format = format;
  if (zwlr_screencopy_frame_v1_get_version(frame) < 3) {
    allocate_shm_buffer(cap, frame);
  }
}

static void frame_flags(void *data, struct zwlr_screencopy_frame_v1 *frame,
                        uint32_t flags) {
  (void)frame;
  struct capture *cap = data;
  cap->flags = flags;
}

static void frame_damage(void *data, struct zwlr_screencopy_frame_v1 *frame,
                         uint32_t x, uint32_t y, uint32_t width,
                         uint32_t height) {
  (void)data;
  (void)frame;
  (void)x;
  (void)y;
  (void)width;
  (void)height;
}

static void frame_linux_dmabuf(void *data,
                               struct zwlr_screencopy_frame_v1 *frame,
                               uint32_t format, uint32_t width,
                               uint32_t height) {
  (void)frame;
  struct capture *cap = data;
  if (cap->failed || cap->backend != WAYLAND_BACKEND_DMABUF || !cap->client ||
      !cap->client->dmabuf) {
    return;
  }
  size_t size = 0;
  if (cap->width != 0 || width == 0 || width > INT_MAX / 4 ||
      !screencopy_buffer_layout(width, height, width * 4, SIZE_MAX, &size)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return;
  }
  cap->using_dmabuf = 1;
  cap->width = (int)width;
  cap->height = (int)height;
  cap->format = format;
  if (!screencopy_pixel_format_supported(format, 1)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrPixelFormat;
  }
}

static void frame_buffer_done(void *data,
                              struct zwlr_screencopy_frame_v1 *frame) {
  struct capture *cap = data;
  if (cap->failed || cap->buffer) {
    return;
  }
  if (!cap->using_dmabuf) {
    allocate_shm_buffer(cap, frame);
    return;
  }
  struct persistent_wl_client *client = cap->client;
  cap->drm_fd = drm_find_render_node(client->fb.main_dev);
  if (cap->drm_fd < 0) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufDevice;
    return;
  }
  cap->gbm = gbm_create_device(cap->drm_fd);
  if (!cap->gbm) {
    close(cap->drm_fd);
    cap->drm_fd = -1;
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufDevice;
    return;
  }
  uint64_t mods[64];
  size_t mod_count = 0;
  for (size_t i = 0; i < client->fb.mods_len && mod_count < 64; ++i) {
    if (client->fb.mods[i].format == cap->format) {
      mods[mod_count++] = client->fb.mods[i].modifier;
    }
  }
  if (mod_count > 0) {
    cap->bo = gbm_bo_create_with_modifiers(cap->gbm, (uint32_t)cap->width,
                                           (uint32_t)cap->height, cap->format,
                                           mods, mod_count);
  } else {
    if (!gbm_device_is_format_supported(
            cap->gbm, cap->format, GBM_BO_USE_LINEAR | GBM_BO_USE_RENDERING)) {
      gbm_device_destroy(cap->gbm);
      cap->gbm = NULL;
      close(cap->drm_fd);
      cap->drm_fd = -1;
      cap->failed = 1;
      cap->err_code = ScreengrabErrDmabufModifiers;
      return;
    }
    cap->bo =
        gbm_bo_create(cap->gbm, (uint32_t)cap->width, (uint32_t)cap->height,
                      cap->format, GBM_BO_USE_LINEAR | GBM_BO_USE_RENDERING);
  }
  if (!cap->bo) {
    gbm_device_destroy(cap->gbm);
    cap->gbm = NULL;
    close(cap->drm_fd);
    cap->drm_fd = -1;
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufModifiers;
    return;
  }
  int fd = gbm_bo_get_fd(cap->bo);
  if (fd < 0) {
    gbm_bo_destroy(cap->bo);
    cap->bo = NULL;
    gbm_device_destroy(cap->gbm);
    cap->gbm = NULL;
    close(cap->drm_fd);
    cap->drm_fd = -1;
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufImport;
    return;
  }
  uint32_t stride = gbm_bo_get_stride(cap->bo);
  size_t size = 0;
  if (!screencopy_buffer_layout(cap->width, cap->height, stride, SIZE_MAX, &size)) {
    close(fd);
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufImport;
    return;
  }
  cap->stride = (int)stride;
  struct zwp_linux_buffer_params_v1 *params =
      zwp_linux_dmabuf_v1_create_params(client->dmabuf);
  if (!params) {
    close(fd);
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufImport;
    return;
  }
  zwp_linux_buffer_params_v1_add(params, fd, 0, 0, (uint32_t)cap->stride, 0, 0);
  cap->buffer = zwp_linux_buffer_params_v1_create_immed(
      params, cap->width, cap->height, cap->format, 0);
  zwp_linux_buffer_params_v1_destroy(params);
  close(fd);
  if (!cap->buffer) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrDmabufImport;
    return;
  }
  zwlr_screencopy_frame_v1_copy(frame, cap->buffer);
}

static void frame_ready(void *data, struct zwlr_screencopy_frame_v1 *frame,
                        uint32_t tv_sec_hi, uint32_t tv_sec_lo,
                        uint32_t tv_nsec) {
  (void)frame;
  (void)tv_sec_hi;
  (void)tv_sec_lo;
  (void)tv_nsec;
  struct capture *cap = data;
  cap->done = 1;
}

static void frame_failed(void *data, struct zwlr_screencopy_frame_v1 *frame) {
  (void)frame;
  struct capture *cap = data;
  cap->failed = 1;
  cap->err_code = ScreengrabErrFailed;
}

static const struct zwlr_screencopy_frame_v1_listener frame_listener = {
    .buffer = frame_buffer,
    .flags = frame_flags,
    .damage = frame_damage,
    .linux_dmabuf = frame_linux_dmabuf,
    .buffer_done = frame_buffer_done,
    .ready = frame_ready,
    .failed = frame_failed,
};

static long monotonic_millis(void) {
  struct timespec ts;
#ifdef CLOCK_MONOTONIC
  if (clock_gettime(CLOCK_MONOTONIC, &ts) != 0) {
    return -1;
  }
#else
  if (clock_gettime(CLOCK_REALTIME, &ts) != 0) {
    return -1;
  }
#endif
  return ts.tv_sec * 1000L + ts.tv_nsec / 1000000L;
}

// Dispatch pending Wayland events while respecting a real deadline. A plain
// wl_display_dispatch() can block forever and therefore cannot implement a
// timeout by checking the clock after it returns.
static int dispatch_until(struct wl_display *display, long deadline_ms) {
  while (wl_display_prepare_read(display) != 0) {
    if (wl_display_dispatch_pending(display) < 0) {
      return -1;
    }
  }

  if (wl_display_flush(display) < 0 && errno != EAGAIN) {
    wl_display_cancel_read(display);
    return -1;
  }

  long now = monotonic_millis();
  if (now < 0 || now >= deadline_ms) {
    wl_display_cancel_read(display);
    return 0;
  }
  long remaining = deadline_ms - now;
  if (remaining > INT_MAX) {
    remaining = INT_MAX;
  }

  struct pollfd pfd = {
      .fd = wl_display_get_fd(display),
      .events = POLLIN,
      .revents = 0,
  };
  int ready;
  do {
    ready = poll(&pfd, 1, (int)remaining);
  } while (ready < 0 && errno == EINTR);

  if (ready <= 0 || (pfd.revents & (POLLERR | POLLHUP | POLLNVAL))) {
    wl_display_cancel_read(display);
    return ready == 0 ? 0 : -1;
  }
  if (wl_display_read_events(display) < 0) {
    return -1;
  }
  if (wl_display_dispatch_pending(display) < 0) {
    return -1;
  }
  return 1;
}

struct deadline_roundtrip {
  int done;
};

static void deadline_roundtrip_done(void *data, struct wl_callback *callback,
                                    uint32_t serial) {
  (void)serial;
  struct deadline_roundtrip *state = data;
  state->done = 1;
  wl_callback_destroy(callback);
}

static const struct wl_callback_listener deadline_roundtrip_listener = {
    .done = deadline_roundtrip_done,
};

static int roundtrip_until(struct wl_display *display, long deadline_ms) {
  struct wl_callback *callback = wl_display_sync(display);
  if (!callback) {
    return -1;
  }
  struct deadline_roundtrip state = {0};
  if (wl_callback_add_listener(callback, &deadline_roundtrip_listener, &state) <
      0) {
    wl_callback_destroy(callback);
    return -1;
  }
  while (!state.done) {
    int result = dispatch_until(display, deadline_ms);
    if (result <= 0) {
      wl_callback_destroy(callback);
      return result;
    }
  }
  return 1;
}

static void cleanup_capture_frame(struct capture *cap) {
  if (!cap) {
    return;
  }
  if (cap->using_dmabuf) {
    if (cap->data && cap->bo && cap->map_data) {
      gbm_bo_unmap(cap->bo, cap->map_data);
    }
    if (cap->bo) {
      gbm_bo_destroy(cap->bo);
    }
    if (cap->gbm) {
      gbm_device_destroy(cap->gbm);
    }
    if (cap->drm_fd >= 0) {
      close(cap->drm_fd);
    }
    if (cap->buffer) {
      wl_buffer_destroy(cap->buffer);
    }
  } else {
    if (!cap->borrowed_shm && cap->data) {
      robotgo_secure_zero(cap->data, cap->data_size);
      munmap(cap->data, cap->data_size);
    }
    if (!cap->borrowed_shm && cap->buffer) {
      wl_buffer_destroy(cap->buffer);
    }
  }
  if (cap->frame) {
    zwlr_screencopy_frame_v1_destroy(cap->frame);
  }
  cap->frame = NULL;
  cap->buffer = NULL;
  cap->borrowed_shm = 0;
  cap->gbm = NULL;
  cap->bo = NULL;
  cap->map_data = NULL;
  cap->drm_fd = -1;
  cap->data = NULL;
  cap->data_size = 0;
  cap->width = 0;
  cap->height = 0;
  cap->stride = 0;
  cap->done = 0;
  cap->failed = 0;
  cap->using_dmabuf = 0;
  cap->format = 0;
  cap->flags = 0;
  cap->err_code = 0;
}

static void persistent_wl_client_reset_locked(
    struct persistent_wl_client *client) {
  if (!client) {
    return;
  }
  persistent_wl_client_destroy_shm_locked(client);
  if (client->outputs.next && client->outputs.prev) {
    struct output *out, *tmp;
    wl_list_for_each_safe(out, tmp, &client->outputs, link) {
      if (out->xdg_output) {
        zxdg_output_v1_destroy(out->xdg_output);
      }
      if (out->wl_output) {
        wl_output_destroy(out->wl_output);
      }
      wl_list_remove(&out->link);
      free(out);
    }
  }
  if (client->shm) {
    wl_shm_destroy(client->shm);
  }
  if (client->dmabuf) {
    zwp_linux_dmabuf_v1_destroy(client->dmabuf);
  }
  if (client->xdg_output_manager) {
    zxdg_output_manager_v1_destroy(client->xdg_output_manager);
  }
  if (client->manager) {
    zwlr_screencopy_manager_v1_destroy(client->manager);
  }
  if (client->fb.fb) {
    if (client->fb.table) {
      munmap(client->fb.table, client->fb.table_count * sizeof(struct fm_entry));
    }
    zwp_linux_dmabuf_feedback_v1_destroy(client->fb.fb);
  }
  if (client->fb.mods) {
    free(client->fb.mods);
  }
  if (client->registry) {
    wl_registry_destroy(client->registry);
  }
  if (client->display) {
    wl_display_disconnect(client->display);
  }
  memset(client, 0, sizeof(*client));
  wl_list_init(&client->outputs);
}

static void wl_resolve_endpoint_id(struct wl_endpoint_id *out) {
  memset(out, 0, sizeof(*out));
  const char *ws = getenv("WAYLAND_SOCKET");
  if (ws && ws[0] != '\0') {
    return;
  }
  const char *rt = getenv("XDG_RUNTIME_DIR");
  const char *wd = getenv("WAYLAND_DISPLAY");
  if (!wd || wd[0] == '\0') {
    wd = "wayland-0";
  }
  if (rt) {
    snprintf(out->runtime_dir, sizeof(out->runtime_dir), "%s", rt);
  }
  snprintf(out->wayland_display, sizeof(out->wayland_display), "%s", wd);

  char path[PATH_MAX];
  int n = 0;
  if (wd[0] == '/') {
    n = snprintf(path, sizeof(path), "%s", wd);
  } else if (rt && rt[0] != '\0') {
    n = snprintf(path, sizeof(path), "%s/%s", rt, wd);
  } else {
    return;
  }
  if (n <= 0 || (size_t)n >= sizeof(path)) {
    return;
  }
  struct stat st;
  if (stat(path, &st) == 0) {
    out->has_stat = 1;
    out->dev = st.st_dev;
    out->ino = st.st_ino;
  }
}

static int wl_endpoint_matches(const struct wl_endpoint_id *a,
                               const struct wl_endpoint_id *b) {
  if (!a->has_stat || !b->has_stat) {
    return 0;
  }
  return a->dev == b->dev && a->ino == b->ino &&
         strcmp(a->runtime_dir, b->runtime_dir) == 0 &&
         strcmp(a->wayland_display, b->wayland_display) == 0;
}

static int persistent_wl_client_drain_nonblocking_locked(
    struct persistent_wl_client *client) {
  if (!client || !client->display || wl_display_get_error(client->display) != 0) {
    return -1;
  }
  if (wl_display_dispatch_pending(client->display) < 0) {
    return -1;
  }
  for (int iter = 0; iter < 16; ++iter) {
    while (wl_display_prepare_read(client->display) != 0) {
      if (wl_display_dispatch_pending(client->display) < 0) {
        return -1;
      }
    }
    struct pollfd pfd = {
        .fd = wl_display_get_fd(client->display),
        .events = POLLIN,
        .revents = 0,
    };
    int ready;
    do {
      ready = poll(&pfd, 1, 0);
    } while (ready < 0 && errno == EINTR);
    if (ready < 0 || (pfd.revents & (POLLERR | POLLHUP | POLLNVAL))) {
      wl_display_cancel_read(client->display);
      return -1;
    }
    if (ready == 0) {
      wl_display_cancel_read(client->display);
      return 0;
    }
    if (wl_display_read_events(client->display) < 0) {
      return -1;
    }
    if (wl_display_dispatch_pending(client->display) < 0) {
      return -1;
    }
    if (client->invalidated) {
      return -1;
    }
  }
  return 0;
}

static int persistent_wl_client_ensure_locked(
    struct persistent_wl_client *client, long deadline_ms, int *err_out) {
  struct wl_endpoint_id ep;
  wl_resolve_endpoint_id(&ep);

  if (client->connected) {
    if (!wl_endpoint_matches(&client->endpoint, &ep) || client->invalidated ||
        persistent_wl_client_drain_nonblocking_locked(client) < 0) {
      persistent_wl_client_reset_locked(client);
    } else {
      return 1;
    }
  } else {
    wl_list_init(&client->outputs);
  }

  client->display = wl_display_connect(NULL);
  if (!client->display) {
    if (err_out) {
      *err_out = ScreengrabErrDisplay;
    }
    return 0;
  }
  client->registry = wl_display_get_registry(client->display);
  if (!client->registry) {
    if (err_out) {
      *err_out = ScreengrabErrFailed;
    }
    persistent_wl_client_reset_locked(client);
    return 0;
  }
  wl_registry_add_listener(client->registry, &registry_listener, client);
  int roundtrip_result = roundtrip_until(client->display, deadline_ms);
  if (roundtrip_result <= 0) {
    if (err_out) {
      *err_out = roundtrip_result == 0 ? ScreengrabErrTimeout : ScreengrabErrFailed;
    }
    persistent_wl_client_reset_locked(client);
    return 0;
  }
  // Drain output listeners so geometry/mode/scale metadata is populated.
  roundtrip_result = roundtrip_until(client->display, deadline_ms);
  if (roundtrip_result <= 0) {
    if (err_out) {
      *err_out = roundtrip_result == 0 ? ScreengrabErrTimeout : ScreengrabErrFailed;
    }
    persistent_wl_client_reset_locked(client);
    return 0;
  }
  if (client->manager) {
    atomic_store(&robotgo_last_screencopy_version,
                 zwlr_screencopy_manager_v1_get_version(client->manager));
  }
  client->endpoint = ep;
  client->connected = 1;
  return 1;
}

void robotgo_wayland_capture_close(void) {
  pthread_mutex_lock(&robotgo_wl_capture_mu);
  persistent_wl_client_reset_locked(&robotgo_wl_client);
  pthread_mutex_unlock(&robotgo_wl_capture_mu);
}

int robotgo_wayland_cached_screen_rect(int32_t display_id, int32_t *x,
                                       int32_t *y, int32_t *w, int32_t *h) {
  if (display_id < -1) {
    return -1;
  }
  pthread_mutex_lock(&robotgo_wl_capture_mu);
  long now = monotonic_millis();
  long deadline_ms = now >= 0 ? now + 2000L : 2000L;
  int err_code = ScreengrabOK;
  if (!persistent_wl_client_ensure_locked(&robotgo_wl_client, deadline_ms,
                                          &err_code) ||
      wl_list_empty(&robotgo_wl_client.outputs)) {
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    return -1;
  }

  int rx = 0, ry = 0, rw = 0, rh = 0;
  int ok = 0;
  if (display_id >= 0) {
    struct output *out =
        output_by_stable_index(&robotgo_wl_client.outputs, display_id);
    if (out) {
      output_logical_origin(out, &rx, &ry);
      output_logical_size(out, &rw, &rh);
      ok = rw > 0 && rh > 0;
    }
  } else {
    int have = 0;
    long long min_x = 0, min_y = 0, max_x = 0, max_y = 0;
    struct output *it;
    wl_list_for_each(it, &robotgo_wl_client.outputs, link) {
      int ox = 0, oy = 0, lw = 0, lh = 0;
      output_logical_origin(it, &ox, &oy);
      output_logical_size(it, &lw, &lh);
      if (lw <= 0 || lh <= 0) {
        continue;
      }
      long long x2 = (long long)ox + (long long)lw;
      long long y2 = (long long)oy + (long long)lh;
      if (!have) {
        min_x = ox;
        min_y = oy;
        max_x = x2;
        max_y = y2;
        have = 1;
      } else {
        if (ox < min_x) min_x = ox;
        if (oy < min_y) min_y = oy;
        if (x2 > max_x) max_x = x2;
        if (y2 > max_y) max_y = y2;
      }
    }
    if (have && min_x >= INT_MIN && min_x <= INT_MAX &&
        min_y >= INT_MIN && min_y <= INT_MAX &&
        max_x - min_x > 0 && max_x - min_x <= INT_MAX &&
        max_y - min_y > 0 && max_y - min_y <= INT_MAX) {
      rx = (int)min_x;
      ry = (int)min_y;
      rw = (int)(max_x - min_x);
      rh = (int)(max_y - min_y);
      ok = 1;
    }
  }
  pthread_mutex_unlock(&robotgo_wl_capture_mu);
  if (!ok) {
    return -1;
  }
  if (x) *x = (int32_t)rx;
  if (y) *y = (int32_t)ry;
  if (w) *w = (int32_t)rw;
  if (h) *h = (int32_t)rh;
  return 0;
}

int robotgo_wayland_screencopy_ready(void) {
  struct persistent_wl_client probe = {0};
  wl_list_init(&probe.outputs);

  probe.display = wl_display_connect(NULL);
  if (!probe.display) {
    atomic_store(&robotgo_last_screencopy_version, 0);
    return 0;
  }
  probe.registry = wl_display_get_registry(probe.display);
  if (!probe.registry) {
    persistent_wl_client_reset_locked(&probe);
    atomic_store(&robotgo_last_screencopy_version, 0);
    return 0;
  }
  wl_registry_add_listener(probe.registry, &registry_listener, &probe);
  if (wl_display_roundtrip(probe.display) < 0 ||
      wl_display_roundtrip(probe.display) < 0) {
    persistent_wl_client_reset_locked(&probe);
    atomic_store(&robotgo_last_screencopy_version, 0);
    return 0;
  }

  uint32_t version = probe.manager
                         ? zwlr_screencopy_manager_v1_get_version(probe.manager)
                         : 0;
  atomic_store(&robotgo_last_screencopy_version, version);
  int ready = probe.manager != NULL && !wl_list_empty(&probe.outputs) &&
              (probe.shm != NULL || probe.dmabuf != NULL);
  persistent_wl_client_reset_locked(&probe);
  return ready;
}

uint32_t robotgo_wayland_screencopy_version(void) {
  return atomic_load(&robotgo_last_screencopy_version);
}

static int run_screencopy_frame_locked(struct persistent_wl_client *client,
                                       struct capture *cap,
                                       struct output *out, int use_region,
                                       int32_t rx, int32_t ry, int32_t rw,
                                       int32_t rh, long deadline_ms) {
  cap->client = client;
  cap->drm_fd = -1;
  if (use_region) {
    cap->frame = zwlr_screencopy_manager_v1_capture_output_region(
        client->manager, 0, out->wl_output, rx, ry, rw, rh);
  } else {
    cap->frame = zwlr_screencopy_manager_v1_capture_output(client->manager, 0,
                                                           out->wl_output);
  }
  if (!cap->frame) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
    return 0;
  }
  zwlr_screencopy_frame_v1_add_listener(cap->frame, &frame_listener, cap);

  while (!cap->done && !cap->failed) {
    int dres = dispatch_until(client->display, deadline_ms);
    if (dres < 0) {
      cap->failed = 1;
      cap->err_code = ScreengrabErrFailed;
      break;
    }
    if (dres == 0) {
      cap->failed = 1;
      cap->err_code = ScreengrabErrTimeout;
      break;
    }
  }

  if (!cap->failed && cap->using_dmabuf && (!cap->bo || !cap->buffer)) {
    cap->failed = 1;
    cap->err_code = ScreengrabErrFailed;
  }
  if (!cap->failed && cap->using_dmabuf) {
    uint32_t stride = 0;
    cap->data =
        gbm_bo_map(cap->bo, 0, 0, (uint32_t)cap->width, (uint32_t)cap->height,
                   GBM_BO_TRANSFER_READ, &stride, &cap->map_data);
    if (!cap->data) {
      cap->failed = 1;
      cap->err_code = ScreengrabErrDmabufMap;
    } else if (!screencopy_buffer_layout(cap->width, cap->height, stride,
                                         SIZE_MAX, &cap->data_size)) {
      cap->failed = 1;
      cap->err_code = ScreengrabErrDmabufMap;
    } else {
      cap->stride = (int)stride;
    }
  }
  return !cap->failed && cap->data != NULL;
}

// capture_screen_wayland_impl performs the actual capture logic using a
// persistent Wayland client and reusable SHM buffer pool. The backend
// parameter selects whether dmabuf (zero-copy) or wl_shm (shared memory)
// should be used.
MMBitmapRef capture_screen_wayland_impl(int32_t x, int32_t y, int32_t w,
                                        int32_t h, int32_t display_id,
                                        int8_t isPid, int32_t backend,
                                        long deadline_ms, int32_t *err) {
  (void)isPid;
  if (err) {
    *err = ScreengrabOK;
  }

  pthread_mutex_lock(&robotgo_wl_capture_mu);

  int ensure_err = ScreengrabOK;
  if (!persistent_wl_client_ensure_locked(&robotgo_wl_client, deadline_ms,
                                          &ensure_err)) {
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ensure_err ? ensure_err : ScreengrabErrFailed;
    }
    return NULL;
  }
  struct persistent_wl_client *client = &robotgo_wl_client;

  if (backend == WAYLAND_BACKEND_DMABUF &&
      (!client->dmabuf || client->dmabuf_unavailable)) {
    // Preserve the healthy persistent client and pooled SHM buffer so
    // WaylandBackendAuto's immediate WL_SHM fallback does not reconnect.
    client->dmabuf_unavailable = 1;
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrDmabufDevice;
    }
    return NULL;
  }
  if (!client->manager) {
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrNoManager;
    }
    return NULL;
  }
  if (wl_list_empty(&client->outputs)) {
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrNoOutputs;
    }
    return NULL;
  }
  if ((backend == WAYLAND_BACKEND_WL_SHM && !client->shm) ||
      (!client->shm && !client->dmabuf)) {
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrFailed;
    }
    return NULL;
  }
  if (backend == WAYLAND_BACKEND_DMABUF && client->dmabuf &&
      !client->fb_queried &&
      wl_proxy_get_version((struct wl_proxy *)client->dmabuf) >= 4) {
    client->fb.fb = zwp_linux_dmabuf_v1_get_default_feedback(client->dmabuf);
    if (client->fb.fb) {
      zwp_linux_dmabuf_feedback_v1_add_listener(client->fb.fb,
                                                &feedback_listener, client);
      int roundtrip_result = roundtrip_until(client->display, deadline_ms);
      if (roundtrip_result <= 0) {
        persistent_wl_client_reset_locked(client);
        pthread_mutex_unlock(&robotgo_wl_capture_mu);
        if (err) {
          *err = roundtrip_result == 0 ? ScreengrabErrTimeout : ScreengrabErrFailed;
        }
        return NULL;
      }
      client->fb_queried = 1;
    }
  }

  struct output *out = NULL;
  if (display_id >= 0) {
    out = output_by_stable_index(&client->outputs, display_id);
    if (!out) {
      pthread_mutex_unlock(&robotgo_wl_capture_mu);
      if (err) {
        *err = ScreengrabErrNoOutputs;
      }
      return NULL;
    }
  }
  if (!out) {
    struct int_rect req = {x, y, w > 0 ? w : 1, h > 0 ? h : 1};
    long long best_area = -1;
    struct output *it;
    wl_list_for_each(it, &client->outputs, link) {
      int lw = 0;
      int lh = 0;
      int ox = 0;
      int oy = 0;
      output_logical_size(it, &lw, &lh);
      output_logical_origin(it, &ox, &oy);
      if (lw <= 0 || lh <= 0) {
        continue;
      }
      struct int_rect out_rect = {ox, oy, lw, lh};
      long long area = 0;
      if (rect_candidate_is_better(req, out_rect, best_area, &area)) {
        best_area = area;
        out = it;
      }
    }
  }
  if (!out) {
    out = wl_container_of(client->outputs.next, out, link);
  }
  if (!out) {
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrNoOutputs;
    }
    return NULL;
  }

  // Convert global logical capture rectangle to output-local logical coords.
  int out_ox = 0;
  int out_oy = 0;
  int out_lw = 0;
  int out_lh = 0;
  output_logical_origin(out, &out_ox, &out_oy);
  output_logical_size(out, &out_lw, &out_lh);

  long long local_x = (long long)x - (long long)out_ox;
  long long local_y = (long long)y - (long long)out_oy;
  int crop_lx = local_x > INT_MAX ? INT_MAX :
                local_x < INT_MIN ? INT_MIN : (int)local_x;
  int crop_ly = local_y > INT_MAX ? INT_MAX :
                local_y < INT_MIN ? INT_MIN : (int)local_y;
  int crop_lw = w;
  int crop_lh = h;
  x = crop_lx;
  y = crop_ly;
  w = crop_lw;
  h = crop_lh;

  int try_region =
      out->transform == WL_OUTPUT_TRANSFORM_NORMAL &&
      out_lw > 0 && out_lh > 0 &&
      crop_lw > 0 && crop_lh > 0 &&
      crop_lx >= 0 && crop_ly >= 0 &&
      (long long)crop_lx + (long long)crop_lw <= out_lw &&
      (long long)crop_ly + (long long)crop_lh <= out_lh &&
      (crop_lx > 0 || crop_ly > 0 || crop_lw < out_lw || crop_lh < out_lh);

  struct capture cap = {0};
  cap.backend = backend;
  int used_region = 0;
  int ok = 0;
  if (try_region) {
    used_region = 1;
    ok = run_screencopy_frame_locked(client, &cap, out, 1, crop_lx, crop_ly,
                                     crop_lw, crop_lh, deadline_ms);
    if (!ok && cap.err_code == ScreengrabErrFailed &&
        wl_display_get_error(client->display) == 0 &&
        monotonic_millis() < deadline_ms) {
      cleanup_capture_frame(&cap);
      persistent_wl_client_destroy_shm_locked(client);
      wl_display_flush(client->display);
      memset(&cap, 0, sizeof(cap));
      cap.backend = backend;
      used_region = 0;
      ok = run_screencopy_frame_locked(client, &cap, out, 0, 0, 0, 0, 0,
                                       deadline_ms);
    }
  } else {
    ok = run_screencopy_frame_locked(client, &cap, out, 0, 0, 0, 0, 0,
                                     deadline_ms);
  }

  if (!ok) {
    int32_t code = cap.err_code ? cap.err_code : ScreengrabErrFailed;
    int dmabuf_cap_err =
        backend == WAYLAND_BACKEND_DMABUF &&
        (code == ScreengrabErrDmabufDevice ||
         code == ScreengrabErrDmabufModifiers ||
         code == ScreengrabErrDmabufImport ||
         code == ScreengrabErrDmabufMap);
    cleanup_capture_frame(&cap);
    if (dmabuf_cap_err && client->display &&
        wl_display_get_error(client->display) == 0) {
      client->dmabuf_unavailable = 1;
      wl_display_flush(client->display);
    } else {
      persistent_wl_client_reset_locked(client);
    }
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = code;
    }
    return NULL;
  }

  if (used_region) {
    x = 0;
    y = 0;
    w = cap.width;
    h = cap.height;
  } else {
    if (x < 0)
      x = 0;
    if (y < 0)
      y = 0;
    map_logical_rect_to_buffer(out, cap.width, cap.height, out_lw, out_lh, &x,
                               &y, &w, &h);
  }
  if (x >= cap.width || y >= cap.height) {
    cleanup_capture_frame(&cap);
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrFailed;
    }
    return NULL;
  }
  if (w <= 0 || w > cap.width - x) {
    w = cap.width - x;
  }
  if (h <= 0 || h > cap.height - y) {
    h = cap.height - y;
  }

  size_t size = 0;
  if (!screencopy_buffer_layout(w, h, (uint32_t)w * 4, SIZE_MAX, &size)) {
    cleanup_capture_frame(&cap);
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrFailed;
    }
    return NULL;
  }
  size_t stride = (size_t)w * 4;
  uint8_t *rgba = malloc(size);
  if (!rgba) {
    cleanup_capture_frame(&cap);
    persistent_wl_client_reset_locked(client);
    pthread_mutex_unlock(&robotgo_wl_capture_mu);
    if (err) {
      *err = ScreengrabErrFailed;
    }
    return NULL;
  }
  uint8_t *src = cap.data;
  for (int row = 0; row < h; ++row) {
    for (int col = 0; col < w; ++col) {
      size_t sidx = screencopy_pixel_offset(cap.height, cap.stride, col + x,
                                            row + y, cap.flags);
      size_t didx = (size_t)row * stride + (size_t)col * 4;
      if (!screencopy_pixel_to_bitmap_bgra(rgba + didx, src + sidx, cap.format,
                                           cap.using_dmabuf)) {
        robotgo_secure_zero(rgba, size);
        free(rgba);
        cleanup_capture_frame(&cap);
        persistent_wl_client_reset_locked(client);
        pthread_mutex_unlock(&robotgo_wl_capture_mu);
        if (err) {
          *err = ScreengrabErrPixelFormat;
        }
        return NULL;
      }
    }
  }

  // Zero reusable SHM pixels immediately after copying out so desktop contents
  // are never retained in idle shared memory (AGENTS.md §8).
  if (!cap.using_dmabuf && client->shm_data && client->shm_size > 0) {
    robotgo_secure_zero(client->shm_data, client->shm_size);
  }
  cleanup_capture_frame(&cap);
  if (client->display) {
    wl_display_flush(client->display);
  }
  pthread_mutex_unlock(&robotgo_wl_capture_mu);

  MMBitmapRef bitmap = createMMBitmap_c(rgba, w, h, stride, 32, 4);
  if (!bitmap) {
    robotgo_secure_zero(rgba, size);
    free(rgba);
    if (err) {
      *err = ScreengrabErrFailed;
    }
    return NULL;
  }
  return bitmap;
}

// --- Damage-driven continuous Wayland screencopy stream (copy_with_damage) ---

struct robotgo_wl_damage_stream {
  struct persistent_wl_client client;
  struct output *out;
  int display_id;
  int wake_fd[2];
  _Atomic int stopped;
};

struct damage_frame_state {
  struct persistent_wl_client *client;
  struct zwlr_screencopy_frame_v1 *frame;
  int wait_damage;
  int width;
  int height;
  int stride;
  uint32_t format;
  uint32_t flags;
  int done;
  int failed;
  int copied;
  int err_code;
  int has_damage;
  int dmg_x1;
  int dmg_y1;
  int dmg_x2;
  int dmg_y2;
};

static void damage_stream_alloc_and_copy(struct damage_frame_state *st,
                                         struct zwlr_screencopy_frame_v1 *frame) {
  size_t size = 0;
  struct persistent_wl_client *client = st->client;
  if (!client || !client->shm ||
      !screencopy_buffer_layout(st->width, st->height, st->stride, INT_MAX,
                                &size)) {
    st->failed = 1;
    st->err_code = ScreengrabErrFailed;
    return;
  }
  if (!(client->shm_buffer && client->shm_data && client->shm_size == size &&
        client->shm_width == st->width && client->shm_height == st->height &&
        client->shm_stride == st->stride && client->shm_format == st->format)) {
    persistent_wl_client_destroy_shm_locked(client);
    int fd = robotgo_memfd_create("robotgo-wl", MFD_CLOEXEC);
    if (fd < 0) {
      st->failed = 1;
      st->err_code = ScreengrabErrFailed;
      return;
    }
    if (ftruncate(fd, (off_t)size) < 0) {
      close(fd);
      st->failed = 1;
      st->err_code = ScreengrabErrFailed;
      return;
    }
    void *mapped = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    if (mapped == MAP_FAILED) {
      close(fd);
      st->failed = 1;
      st->err_code = ScreengrabErrFailed;
      return;
    }
    struct wl_shm_pool *pool = wl_shm_create_pool(client->shm, fd, (int)size);
    if (!pool) {
      munmap(mapped, size);
      close(fd);
      st->failed = 1;
      st->err_code = ScreengrabErrFailed;
      return;
    }
    struct wl_buffer *buf = wl_shm_pool_create_buffer(
        pool, 0, st->width, st->height, st->stride, st->format);
    wl_shm_pool_destroy(pool);
    close(fd);
    if (!buf) {
      munmap(mapped, size);
      st->failed = 1;
      st->err_code = ScreengrabErrFailed;
      return;
    }
    client->shm_buffer = buf;
    client->shm_data = mapped;
    client->shm_size = size;
    client->shm_width = st->width;
    client->shm_height = st->height;
    client->shm_stride = st->stride;
    client->shm_format = st->format;
  }
  if (st->wait_damage && zwlr_screencopy_frame_v1_get_version(frame) >= 2) {
    zwlr_screencopy_frame_v1_copy_with_damage(frame, client->shm_buffer);
  } else {
    zwlr_screencopy_frame_v1_copy(frame, client->shm_buffer);
  }
  st->copied = 1;
}

static void damage_frame_buffer(void *data,
                                struct zwlr_screencopy_frame_v1 *frame,
                                uint32_t format, uint32_t width,
                                uint32_t height, uint32_t stride) {
  struct damage_frame_state *st = data;
  if (st->failed) {
    return;
  }
  size_t size = 0;
  if (st->width != 0 ||
      !screencopy_buffer_layout(width, height, stride, INT_MAX, &size)) {
    st->failed = 1;
    st->err_code = ScreengrabErrFailed;
    return;
  }
  if (!screencopy_pixel_format_supported(format, 0)) {
    st->failed = 1;
    st->err_code = ScreengrabErrPixelFormat;
    return;
  }
  st->width = (int)width;
  st->height = (int)height;
  st->stride = (int)stride;
  st->format = format;
  if (zwlr_screencopy_frame_v1_get_version(frame) < 3) {
    damage_stream_alloc_and_copy(st, frame);
  }
}

static void damage_frame_flags(void *data,
                               struct zwlr_screencopy_frame_v1 *frame,
                               uint32_t flags) {
  (void)frame;
  struct damage_frame_state *st = data;
  st->flags = flags;
}

static void damage_frame_damage(void *data,
                                struct zwlr_screencopy_frame_v1 *frame,
                                uint32_t x, uint32_t y, uint32_t width,
                                uint32_t height) {
  (void)frame;
  struct damage_frame_state *st = data;
  if (width == 0 || height == 0) {
    return;
  }
  int x1 = x > (uint32_t)INT_MAX ? INT_MAX : (int)x;
  int y1 = y > (uint32_t)INT_MAX ? INT_MAX : (int)y;
  long long x2l = (long long)x1 + (long long)width;
  long long y2l = (long long)y1 + (long long)height;
  int x2 = x2l > INT_MAX ? INT_MAX : (int)x2l;
  int y2 = y2l > INT_MAX ? INT_MAX : (int)y2l;
  if (!st->has_damage) {
    st->has_damage = 1;
    st->dmg_x1 = x1;
    st->dmg_y1 = y1;
    st->dmg_x2 = x2;
    st->dmg_y2 = y2;
  } else {
    if (x1 < st->dmg_x1) st->dmg_x1 = x1;
    if (y1 < st->dmg_y1) st->dmg_y1 = y1;
    if (x2 > st->dmg_x2) st->dmg_x2 = x2;
    if (y2 > st->dmg_y2) st->dmg_y2 = y2;
  }
}

static void damage_frame_linux_dmabuf(void *data,
                                      struct zwlr_screencopy_frame_v1 *frame,
                                      uint32_t format, uint32_t width,
                                      uint32_t height) {
  (void)data;
  (void)frame;
  (void)format;
  (void)width;
  (void)height;
}

static void damage_frame_buffer_done(void *data,
                                     struct zwlr_screencopy_frame_v1 *frame) {
  struct damage_frame_state *st = data;
  if (st->failed || st->copied) {
    return;
  }
  damage_stream_alloc_and_copy(st, frame);
}

static void damage_frame_ready(void *data,
                               struct zwlr_screencopy_frame_v1 *frame,
                               uint32_t tv_sec_hi, uint32_t tv_sec_lo,
                               uint32_t tv_nsec) {
  (void)frame;
  (void)tv_sec_hi;
  (void)tv_sec_lo;
  (void)tv_nsec;
  struct damage_frame_state *st = data;
  st->done = 1;
}

static void damage_frame_failed(void *data,
                                struct zwlr_screencopy_frame_v1 *frame) {
  (void)frame;
  struct damage_frame_state *st = data;
  st->failed = 1;
  st->err_code = ScreengrabErrFailed;
}

static const struct zwlr_screencopy_frame_v1_listener damage_frame_listener = {
    .buffer = damage_frame_buffer,
    .flags = damage_frame_flags,
    .damage = damage_frame_damage,
    .linux_dmabuf = damage_frame_linux_dmabuf,
    .buffer_done = damage_frame_buffer_done,
    .ready = damage_frame_ready,
    .failed = damage_frame_failed,
};

static int dispatch_stream_until(struct wl_display *display, int wake_fd,
                                 _Atomic int *stopped, long deadline_ms) {
  if (atomic_load(stopped)) {
    return -2;
  }
  while (wl_display_prepare_read(display) != 0) {
    int dispatched = wl_display_dispatch_pending(display);
    if (dispatched < 0) {
      return -1;
    }
    if (atomic_load(stopped)) {
      return -2;
    }
    if (dispatched > 0) {
      return 1;
    }
  }
  if (wl_display_flush(display) < 0 && errno != EAGAIN) {
    wl_display_cancel_read(display);
    return -1;
  }
  long now = monotonic_millis();
  if (now < 0 || now >= deadline_ms) {
    wl_display_cancel_read(display);
    return 0;
  }
  long remaining = deadline_ms - now;
  if (remaining > INT_MAX) {
    remaining = INT_MAX;
  }
  struct pollfd pfds[2];
  pfds[0].fd = wl_display_get_fd(display);
  pfds[0].events = POLLIN;
  pfds[0].revents = 0;
  pfds[1].fd = wake_fd;
  pfds[1].events = POLLIN;
  pfds[1].revents = 0;
  int ready;
  do {
    ready = poll(pfds, 2, (int)remaining);
  } while (ready < 0 && errno == EINTR);
  if (ready <= 0) {
    wl_display_cancel_read(display);
    return ready == 0 ? 0 : -1;
  }
  if ((pfds[1].revents & (POLLIN | POLLERR | POLLHUP | POLLNVAL)) ||
      atomic_load(stopped)) {
    wl_display_cancel_read(display);
    char drain[16];
    while (read(wake_fd, drain, sizeof(drain)) > 0) {
    }
    return -2;
  }
  if (pfds[0].revents & (POLLERR | POLLHUP | POLLNVAL)) {
    wl_display_cancel_read(display);
    return -1;
  }
  if (wl_display_read_events(display) < 0) {
    return -1;
  }
  if (wl_display_dispatch_pending(display) < 0) {
    return -1;
  }
  return 1;
}

robotgo_wl_damage_stream *robotgo_wayland_damage_stream_open(int32_t display_id,
                                                             int32_t *err) {
  if (err) {
    *err = ScreengrabOK;
  }
  robotgo_wl_damage_stream *stream = calloc(1, sizeof(*stream));
  if (!stream) {
    if (err) *err = ScreengrabErrFailed;
    return NULL;
  }
  stream->display_id = display_id;
  stream->wake_fd[0] = -1;
  stream->wake_fd[1] = -1;
  atomic_store(&stream->stopped, 0);
  wl_list_init(&stream->client.outputs);
  if (pipe(stream->wake_fd) != 0) {
    free(stream);
    if (err) *err = ScreengrabErrFailed;
    return NULL;
  }
  for (int i = 0; i < 2; ++i) {
    int flags = fcntl(stream->wake_fd[i], F_GETFD);
    if (flags >= 0) {
      fcntl(stream->wake_fd[i], F_SETFD, flags | FD_CLOEXEC);
    }
    int fl = fcntl(stream->wake_fd[i], F_GETFL);
    if (fl >= 0) {
      fcntl(stream->wake_fd[i], F_SETFL, fl | O_NONBLOCK);
    }
  }
  long now = monotonic_millis();
  long deadline_ms = now >= 0 ? now + 2000L : 2000L;
  int ensure_err = ScreengrabOK;
  if (!persistent_wl_client_ensure_locked(&stream->client, deadline_ms,
                                          &ensure_err)) {
    close(stream->wake_fd[0]);
    close(stream->wake_fd[1]);
    free(stream);
    if (err) *err = ensure_err ? ensure_err : ScreengrabErrFailed;
    return NULL;
  }
  if (!stream->client.manager || !stream->client.shm ||
      zwlr_screencopy_manager_v1_get_version(stream->client.manager) < 2) {
    persistent_wl_client_reset_locked(&stream->client);
    close(stream->wake_fd[0]);
    close(stream->wake_fd[1]);
    free(stream);
    if (err) *err = ScreengrabErrNoManager;
    return NULL;
  }
  struct output *out = NULL;
  if (display_id >= 0) {
    out = output_by_stable_index(&stream->client.outputs, display_id);
  } else {
    out = output_by_stable_index(&stream->client.outputs, 0);
  }
  if (!out || out->transform != WL_OUTPUT_TRANSFORM_NORMAL) {
    persistent_wl_client_reset_locked(&stream->client);
    close(stream->wake_fd[0]);
    close(stream->wake_fd[1]);
    free(stream);
    if (err) *err = out ? ScreengrabErrFailed : ScreengrabErrNoOutputs;
    return NULL;
  }
  stream->out = out;
  return stream;
}

int robotgo_wayland_damage_stream_next(robotgo_wl_damage_stream *stream,
                                       int wait_damage, int32_t timeout_ms,
                                       uint8_t **out_rgba, int32_t *out_w,
                                       int32_t *out_h, int32_t *out_dx,
                                       int32_t *out_dy, int32_t *out_dw,
                                       int32_t *out_dh, int32_t *out_full,
                                       int32_t *out_err) {
  if (out_err) *out_err = ScreengrabOK;
  if (out_rgba) *out_rgba = NULL;
  if (!stream || !stream->client.display || !stream->client.manager ||
      !stream->out) {
    if (out_err) *out_err = ScreengrabErrFailed;
    return -1;
  }
  if (atomic_load(&stream->stopped) || stream->client.invalidated) {
    if (out_err) *out_err = ScreengrabErrFailed;
    return -1;
  }
  long now = monotonic_millis();
  if (timeout_ms <= 0) {
    timeout_ms = 1000;
  }
  long deadline_ms = now >= 0 ? now + (long)timeout_ms : (long)timeout_ms;

  struct damage_frame_state st = {0};
  st.client = &stream->client;
  st.wait_damage = wait_damage;
  st.frame = zwlr_screencopy_manager_v1_capture_output(
      stream->client.manager, 0, stream->out->wl_output);
  if (!st.frame) {
    if (out_err) *out_err = ScreengrabErrFailed;
    return -1;
  }
  zwlr_screencopy_frame_v1_add_listener(st.frame, &damage_frame_listener, &st);

  while (!st.done && !st.failed && !stream->client.invalidated &&
         !atomic_load(&stream->stopped)) {
    int dres = dispatch_stream_until(stream->client.display, stream->wake_fd[0],
                                     &stream->stopped, deadline_ms);
    if (dres == 0) {
      zwlr_screencopy_frame_v1_destroy(st.frame);
      wl_display_flush(stream->client.display);
      if (out_err) *out_err = ScreengrabErrTimeout;
      return 0;
    }
    if (dres == -2) {
      zwlr_screencopy_frame_v1_destroy(st.frame);
      wl_display_flush(stream->client.display);
      if (out_err) *out_err = ScreengrabErrFailed;
      return -1;
    }
    if (dres < 0) {
      st.failed = 1;
      st.err_code = ScreengrabErrFailed;
      break;
    }
  }
  zwlr_screencopy_frame_v1_destroy(st.frame);
  wl_display_flush(stream->client.display);

  if (st.failed || !st.done || !st.copied || stream->client.invalidated ||
      atomic_load(&stream->stopped) || !stream->client.shm_data ||
      st.width != stream->client.shm_width ||
      st.height != stream->client.shm_height ||
      st.stride != stream->client.shm_stride) {
    if (stream->client.shm_data && stream->client.shm_size > 0) {
      robotgo_secure_zero(stream->client.shm_data, stream->client.shm_size);
    }
    if (out_err) *out_err = st.err_code ? st.err_code : ScreengrabErrFailed;
    return -1;
  }

  size_t out_size = 0;
  if (!screencopy_buffer_layout(st.width, st.height, (uint32_t)st.width * 4,
                                SIZE_MAX, &out_size)) {
    robotgo_secure_zero(stream->client.shm_data, stream->client.shm_size);
    if (out_err) *out_err = ScreengrabErrFailed;
    return -1;
  }
  uint8_t *rgba = malloc(out_size);
  if (!rgba) {
    robotgo_secure_zero(stream->client.shm_data, stream->client.shm_size);
    if (out_err) *out_err = ScreengrabErrFailed;
    return -1;
  }
  // Convert directly to Go image.RGBA byte order (R, G, B, A).
  const uint8_t *src = (const uint8_t *)stream->client.shm_data;
  size_t dst_stride = (size_t)st.width * 4;
  for (int row = 0; row < st.height; ++row) {
    for (int col = 0; col < st.width; ++col) {
      size_t sidx =
          screencopy_pixel_offset(st.height, st.stride, col, row, st.flags);
      uint8_t bgra[4];
      if (!screencopy_pixel_to_bitmap_bgra(bgra, src + sidx, st.format, 0)) {
        robotgo_secure_zero(stream->client.shm_data, stream->client.shm_size);
        robotgo_secure_zero(rgba, out_size);
        free(rgba);
        if (out_err) *out_err = ScreengrabErrPixelFormat;
        return -1;
      }
      uint8_t *dst = rgba + (size_t)row * dst_stride + (size_t)col * 4;
      dst[0] = bgra[2];
      dst[1] = bgra[1];
      dst[2] = bgra[0];
      dst[3] = bgra[3];
    }
  }
  robotgo_secure_zero(stream->client.shm_data, stream->client.shm_size);

  if (out_rgba) *out_rgba = rgba;
  if (out_w) *out_w = (int32_t)st.width;
  if (out_h) *out_h = (int32_t)st.height;
  if (st.has_damage) {
    if (st.dmg_x1 < 0) st.dmg_x1 = 0;
    if (st.dmg_y1 < 0) st.dmg_y1 = 0;
    if (st.dmg_x2 > st.width) st.dmg_x2 = st.width;
    if (st.dmg_y2 > st.height) st.dmg_y2 = st.height;
    if (out_dx) *out_dx = (int32_t)st.dmg_x1;
    if (out_dy) *out_dy = (int32_t)st.dmg_y1;
    if (out_dw) *out_dw = (int32_t)(st.dmg_x2 > st.dmg_x1 ? st.dmg_x2 - st.dmg_x1 : 0);
    if (out_dh) *out_dh = (int32_t)(st.dmg_y2 > st.dmg_y1 ? st.dmg_y2 - st.dmg_y1 : 0);
    if (out_full) *out_full = 0;
  } else {
    if (out_dx) *out_dx = 0;
    if (out_dy) *out_dy = 0;
    if (out_dw) *out_dw = (int32_t)st.width;
    if (out_dh) *out_dh = (int32_t)st.height;
    if (out_full) *out_full = 1;
  }
  return 1;
}

void robotgo_wayland_damage_stream_wake(robotgo_wl_damage_stream *stream) {
  if (!stream) {
    return;
  }
  atomic_store(&stream->stopped, 1);
  if (stream->wake_fd[1] >= 0) {
    char b = 1;
    ssize_t unused = write(stream->wake_fd[1], &b, 1);
    (void)unused;
  }
}

void robotgo_wayland_damage_stream_close(robotgo_wl_damage_stream *stream) {
  if (!stream) {
    return;
  }
  robotgo_wayland_damage_stream_wake(stream);
  persistent_wl_client_reset_locked(&stream->client);
  if (stream->wake_fd[0] >= 0) {
    close(stream->wake_fd[0]);
    stream->wake_fd[0] = -1;
  }
  if (stream->wake_fd[1] >= 0) {
    close(stream->wake_fd[1]);
    stream->wake_fd[1] = -1;
  }
  free(stream);
}

void robotgo_wayland_damage_frame_free(uint8_t *rgba, size_t len) {
  if (!rgba) {
    return;
  }
  if (len > 0) {
    robotgo_secure_zero(rgba, len);
  }
  free(rgba);
}

#endif // IS_LINUX
