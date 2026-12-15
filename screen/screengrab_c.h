#include "../base/bitmap_free_c.h"
#include <stdlib.h> /* malloc() */

#if defined(IS_MACOSX)
#include <ApplicationServices/ApplicationServices.h>
#include <OpenGL/OpenGL.h>
#include <OpenGL/gl.h>
#include <ScreenCaptureKit/ScreenCaptureKit.h>
// Provide shared error codes so Go can reference them cross-platform.
typedef enum {
  ScreengrabOK = 0,
  ScreengrabErrDisplay,
  ScreengrabErrNoManager,
  ScreengrabErrNoOutputs,
  ScreengrabErrDmabufDevice,
  ScreengrabErrDmabufModifiers,
  ScreengrabErrDmabufImport,
  ScreengrabErrDmabufMap,
  ScreengrabErrPixelFormat,
  ScreengrabErrPortal,
  ScreengrabErrTimeout,
  ScreengrabErrFailed,
} ScreengrabError;
// Stubs to satisfy cgo references on non-Linux builds.
typedef void Display;
static inline Display* XGetMainDisplay(void) { return NULL; }
static inline MMBitmapRef capture_screen_portal(int32_t x, int32_t y, int32_t w,
                                                int32_t h, int32_t display_id,
                                                int8_t isPid, int32_t *err) {
  (void)x; (void)y; (void)w; (void)h; (void)display_id; (void)isPid;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
// Provide a stub for capture_screen_wayland so the Go references type-check
// even when compiling on macOS.
static inline MMBitmapRef capture_screen_wayland(int32_t x, int32_t y, int32_t w,
                                                 int32_t h, int32_t display_id,
                                                 int8_t isPid, int32_t backend,
                                                 int32_t *err) {
  (void)x; (void)y; (void)w; (void)h; (void)display_id; (void)isPid; (void)backend;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline MMBitmapRef capture_screen_wayland_timeout(
    int32_t x, int32_t y, int32_t w, int32_t h, int32_t display_id,
    int8_t isPid, int32_t backend, int32_t timeout_ms, int32_t *err) {
  (void)timeout_ms;
  return capture_screen_wayland(x, y, w, h, display_id, isPid, backend, err);
}
static inline int robotgo_wayland_screencopy_ready(void) { return 0; }
static inline uint32_t robotgo_wayland_screencopy_version(void) { return 0; }
static inline void robotgo_wayland_capture_close(void) {}
typedef struct robotgo_wl_damage_stream robotgo_wl_damage_stream;
static inline robotgo_wl_damage_stream *robotgo_wayland_damage_stream_open(
    int32_t display_id, int32_t *err) {
  (void)display_id;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline int robotgo_wayland_damage_stream_next(
    robotgo_wl_damage_stream *stream, int wait_damage, int32_t timeout_ms,
    uint8_t **out_rgba, int32_t *out_w, int32_t *out_h, int32_t *out_dx,
    int32_t *out_dy, int32_t *out_dw, int32_t *out_dh, int32_t *out_full,
    int32_t *out_err) {
  (void)stream; (void)wait_damage; (void)timeout_ms; (void)out_rgba; (void)out_w;
  (void)out_h; (void)out_dx; (void)out_dy; (void)out_dw; (void)out_dh; (void)out_full;
  if (out_err) { *out_err = ScreengrabErrFailed; }
  return -1;
}
static inline void robotgo_wayland_damage_stream_wake(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_stream_close(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_frame_free(uint8_t *rgba, size_t len) { (void)rgba; (void)len; }
#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
#include "../base/xdisplay_c.h"
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#endif

typedef enum {
  ScreengrabOK = 0,
  ScreengrabErrDisplay,
  ScreengrabErrNoManager,
  ScreengrabErrNoOutputs,
  ScreengrabErrDmabufDevice,
  ScreengrabErrDmabufModifiers,
  ScreengrabErrDmabufImport,
  ScreengrabErrDmabufMap,
  ScreengrabErrPixelFormat,
  ScreengrabErrPortal,
  ScreengrabErrTimeout,
  ScreengrabErrFailed,
} ScreengrabError;

#ifdef ROBOTGO_USE_WAYLAND
MMBitmapRef capture_screen_wayland(int32_t x, int32_t y, int32_t w, int32_t h,
                                   int32_t display_id, int8_t isPid,
                                   int32_t backend, int32_t *err);
MMBitmapRef capture_screen_wayland_timeout(
    int32_t x, int32_t y, int32_t w, int32_t h, int32_t display_id,
    int8_t isPid, int32_t backend, int32_t timeout_ms, int32_t *err);
int robotgo_wayland_screencopy_ready(void);
uint32_t robotgo_wayland_screencopy_version(void);
void robotgo_wayland_capture_close(void);
int robotgo_wayland_cached_screen_rect(int32_t display_id, int32_t *x,
                                       int32_t *y, int32_t *w, int32_t *h);
typedef struct robotgo_wl_damage_stream robotgo_wl_damage_stream;
robotgo_wl_damage_stream *robotgo_wayland_damage_stream_open(int32_t display_id,
                                                             int32_t *err);
int robotgo_wayland_damage_stream_next(robotgo_wl_damage_stream *stream,
                                       int wait_damage, int32_t timeout_ms,
                                       uint8_t **out_rgba, int32_t *out_w,
                                       int32_t *out_h, int32_t *out_dx,
                                       int32_t *out_dy, int32_t *out_dw,
                                       int32_t *out_dh, int32_t *out_full,
                                       int32_t *out_err);
void robotgo_wayland_damage_stream_wake(robotgo_wl_damage_stream *stream);
void robotgo_wayland_damage_stream_close(robotgo_wl_damage_stream *stream);
void robotgo_wayland_damage_frame_free(uint8_t *rgba, size_t len);
#endif
// Portal capture is available on Linux regardless of Wayland build tag.
MMBitmapRef capture_screen_portal(int32_t x, int32_t y, int32_t w, int32_t h,
                                  int32_t display_id, int8_t isPid,
                                  int32_t *err);

#ifndef ROBOTGO_USE_WAYLAND
// Provide a stub for capture_screen_wayland when Wayland is not compiled in.
static inline MMBitmapRef capture_screen_wayland(int32_t x, int32_t y,
                                                 int32_t w, int32_t h,
                                                 int32_t display_id,
                                                 int8_t isPid, int32_t backend,
                                                 int32_t *err) {
  (void)x; (void)y; (void)w; (void)h; (void)display_id; (void)isPid; (void)backend;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline MMBitmapRef capture_screen_wayland_timeout(
    int32_t x, int32_t y, int32_t w, int32_t h, int32_t display_id,
    int8_t isPid, int32_t backend, int32_t timeout_ms, int32_t *err) {
  (void)timeout_ms;
  return capture_screen_wayland(x, y, w, h, display_id, isPid, backend, err);
}
static inline int robotgo_wayland_screencopy_ready(void) { return 0; }
static inline uint32_t robotgo_wayland_screencopy_version(void) { return 0; }
static inline void robotgo_wayland_capture_close(void) {}
typedef struct robotgo_wl_damage_stream robotgo_wl_damage_stream;
static inline robotgo_wl_damage_stream *robotgo_wayland_damage_stream_open(
    int32_t display_id, int32_t *err) {
  (void)display_id;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline int robotgo_wayland_damage_stream_next(
    robotgo_wl_damage_stream *stream, int wait_damage, int32_t timeout_ms,
    uint8_t **out_rgba, int32_t *out_w, int32_t *out_h, int32_t *out_dx,
    int32_t *out_dy, int32_t *out_dw, int32_t *out_dh, int32_t *out_full,
    int32_t *out_err) {
  (void)stream; (void)wait_damage; (void)timeout_ms; (void)out_rgba; (void)out_w;
  (void)out_h; (void)out_dx; (void)out_dy; (void)out_dw; (void)out_dh; (void)out_full;
  if (out_err) { *out_err = ScreengrabErrFailed; }
  return -1;
}
static inline void robotgo_wayland_damage_stream_wake(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_stream_close(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_frame_free(uint8_t *rgba, size_t len) { (void)rgba; (void)len; }
#endif
#elif defined(IS_WINDOWS)
#include <string.h>
// Provide minimal definitions so cgo references used in cross-platform Go
// code type-check on Windows builds.
typedef enum {
  ScreengrabOK = 0,
  ScreengrabErrDisplay,
  ScreengrabErrNoManager,
  ScreengrabErrNoOutputs,
  ScreengrabErrDmabufDevice,
  ScreengrabErrDmabufModifiers,
  ScreengrabErrDmabufImport,
  ScreengrabErrDmabufMap,
  ScreengrabErrPixelFormat,
  ScreengrabErrPortal,
  ScreengrabErrTimeout,
  ScreengrabErrFailed,
} ScreengrabError;

// X11 Display stub so code paths guarded by runtime.GOOS checks still
// type-check on Windows.
typedef void Display;
static inline Display* XGetMainDisplay(void) { return NULL; }
#endif
#include "screen_c.h"

#if defined(IS_WINDOWS)
// Windows has no portal/wayland capture; provide stubs to satisfy linking
// when referenced from platform-gated code.
static inline MMBitmapRef capture_screen_portal(int32_t x, int32_t y, int32_t w,
                                                int32_t h, int32_t display_id,
                                                int8_t isPid, int32_t *err) {
  (void)x; (void)y; (void)w; (void)h; (void)display_id; (void)isPid;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}

static inline MMBitmapRef capture_screen_wayland(int32_t x, int32_t y, int32_t w,
                                                 int32_t h, int32_t display_id,
                                                 int8_t isPid, int32_t backend,
                                                 int32_t *err) {
  (void)x; (void)y; (void)w; (void)h; (void)display_id; (void)isPid; (void)backend;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline MMBitmapRef capture_screen_wayland_timeout(
    int32_t x, int32_t y, int32_t w, int32_t h, int32_t display_id,
    int8_t isPid, int32_t backend, int32_t timeout_ms, int32_t *err) {
  (void)timeout_ms;
  return capture_screen_wayland(x, y, w, h, display_id, isPid, backend, err);
}
static inline int robotgo_wayland_screencopy_ready(void) { return 0; }
static inline uint32_t robotgo_wayland_screencopy_version(void) { return 0; }
static inline void robotgo_wayland_capture_close(void) {}
typedef struct robotgo_wl_damage_stream robotgo_wl_damage_stream;
static inline robotgo_wl_damage_stream *robotgo_wayland_damage_stream_open(
    int32_t display_id, int32_t *err) {
  (void)display_id;
  if (err) { *err = ScreengrabErrFailed; }
  return NULL;
}
static inline int robotgo_wayland_damage_stream_next(
    robotgo_wl_damage_stream *stream, int wait_damage, int32_t timeout_ms,
    uint8_t **out_rgba, int32_t *out_w, int32_t *out_h, int32_t *out_dx,
    int32_t *out_dy, int32_t *out_dw, int32_t *out_dh, int32_t *out_full,
    int32_t *out_err) {
  (void)stream; (void)wait_damage; (void)timeout_ms; (void)out_rgba; (void)out_w;
  (void)out_h; (void)out_dx; (void)out_dy; (void)out_dw; (void)out_dh; (void)out_full;
  if (out_err) { *out_err = ScreengrabErrFailed; }
  return -1;
}
static inline void robotgo_wayland_damage_stream_wake(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_stream_close(robotgo_wl_damage_stream *stream) { (void)stream; }
static inline void robotgo_wayland_damage_frame_free(uint8_t *rgba, size_t len) { (void)rgba; (void)len; }
#endif

#if defined(IS_MACOSX) && __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ > 140400
static CGImageRef capture15(CGDirectDisplayID id,
                            CGRect diIntersectDisplayLocal,
                            CGColorSpaceRef colorSpace) {
  dispatch_semaphore_t semaphore = dispatch_semaphore_create(0);
  __block CGImageRef image1 = nil;
  [SCShareableContent getShareableContentWithCompletionHandler:^(
                          SCShareableContent *content, NSError *error) {
    @autoreleasepool {
      if (error) {
        dispatch_semaphore_signal(semaphore);
        return;
      }

      SCDisplay *target = nil;
      for (SCDisplay *display in content.displays) {
        if (display.displayID == id) {
          target = display;
          break;
        }
      }
      if (!target) {
        dispatch_semaphore_signal(semaphore);
        return;
      }

      SCContentFilter *filter =
          [[SCContentFilter alloc] initWithDisplay:target excludingWindows:@[]];
      SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
      config.queueDepth = 5;
      config.sourceRect = diIntersectDisplayLocal;
      config.width = diIntersectDisplayLocal.size.width * sys_scale(id);
      config.height = diIntersectDisplayLocal.size.height * sys_scale(id);
      config.scalesToFit = false;
      config.captureResolution = 1;

      [SCScreenshotManager
          captureImageWithFilter:filter
                   configuration:config
               completionHandler:^(CGImageRef img, NSError *error) {
                 if (!error) {
                   image1 = CGImageCreateCopyWithColorSpace(img, colorSpace);
                 }
                 dispatch_semaphore_signal(semaphore);
               }];
    }
  }];

  dispatch_semaphore_wait(semaphore, DISPATCH_TIME_FOREVER);
  dispatch_release(semaphore);
  return image1;
}
#endif

static inline MMBitmapRef copyMMBitmapFromDisplayInRect(MMRectInt32 rect, int32_t display_id,
                                          int8_t isPid) {
#if defined(IS_MACOSX)
  MMBitmapRef bitmap = NULL;
  uint8_t *buffer = NULL;
  size_t bufferSize = 0;

  CGDirectDisplayID displayID = (CGDirectDisplayID)display_id;
  if (displayID == -1 || displayID == 0) {
    displayID = CGMainDisplayID();
  }

  MMPointInt32 o = rect.origin;
  MMSizeInt32 s = rect.size;
#if __ENVIRONMENT_MAC_OS_X_VERSION_MIN_REQUIRED__ > 140400
  CGColorSpaceRef color = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
  CGImageRef image =
      capture15(displayID, CGRectMake(o.x, o.y, s.w, s.h), color);
  CGColorSpaceRelease(color);
#else
  // This API is deprecated in macos 15, use ScreenCaptureKit's
  // captureScreenshot
  CGImageRef image =
      CGDisplayCreateImageForRect(displayID, CGRectMake(o.x, o.y, s.w, s.h));
#endif
  if (!image) {
    return NULL;
  }

  CFDataRef imageData = CGDataProviderCopyData(CGImageGetDataProvider(image));
  if (!imageData) {
    return NULL;
  }

  bufferSize = CFDataGetLength(imageData);
  buffer = malloc(bufferSize);
  CFDataGetBytes(imageData, CFRangeMake(0, bufferSize), buffer);

  bitmap = createMMBitmap_c(
      buffer, CGImageGetWidth(image), CGImageGetHeight(image),
      CGImageGetBytesPerRow(image), CGImageGetBitsPerPixel(image),
      CGImageGetBitsPerPixel(image) / 8);

  CFRelease(imageData);
  CGImageRelease(image);

  return bitmap;
#elif defined(IS_LINUX)
#if !defined(DISPLAY_SERVER_WAYLAND)
  MMBitmapRef bitmap;
  Display *display = XGetMainDisplay();
  if (display == NULL) {
    return NULL;
  }
  (void)display_id;

  MMPointInt32 o = rect.origin;
  MMSizeInt32 s = rect.size;
  int depth = DefaultDepth(display, DefaultScreen(display));
  unsigned long mask = depth >= (int)(sizeof(unsigned long) * 8)
                           ? ~0UL
                           : (1UL << depth) - 1;
  RobotGoXErrorTrap trap;
  if (!robotgo_xerror_trap_begin(display, &trap)) {
    return NULL;
  }
  XImage *image = XGetImage(display, XDefaultRootWindow(display), (int)o.x,
                            (int)o.y, (unsigned int)s.w, (unsigned int)s.h,
                            mask, ZPixmap);
  if (!robotgo_xerror_trap_end(&trap)) {
    if (image) { XDestroyImage(image); }
    return NULL;
  }
  if (image == NULL) {
    return NULL;
  }

  bitmap = createMMBitmap_c(
      (uint8_t *)image->data, s.w, s.h, (size_t)image->bytes_per_line,
      (uint8_t)image->bits_per_pixel, (uint8_t)image->bits_per_pixel / 8);
  if (bitmap != NULL) {
    /* Steal ownership only after the bitmap accepted the image buffer. */
    image->data = NULL;
  }
  XDestroyImage(image);

  return bitmap;
#else
  (void)rect;
  (void)display_id;
  (void)isPid;
  return NULL;
#endif
#elif defined(IS_WINDOWS)
  MMBitmapRef bitmap;
  void *data;
  HDC screen = NULL, screenMem = NULL;
  HBITMAP dib;
  BITMAPINFO bi;

  int32_t x = rect.origin.x, y = rect.origin.y;
  int32_t w = rect.size.w, h = rect.size.h;

  /* Initialize bitmap info. */
  bi.bmiHeader.biSize = sizeof(bi.bmiHeader);
  bi.bmiHeader.biWidth = (long)w;
  bi.bmiHeader.biHeight = -(long)h; /* Non-cartesian, please */
  bi.bmiHeader.biPlanes = 1;
  bi.bmiHeader.biBitCount = 32;
  bi.bmiHeader.biCompression = BI_RGB;
  bi.bmiHeader.biSizeImage = (DWORD)(4 * w * h);
  bi.bmiHeader.biXPelsPerMeter = 0;
  bi.bmiHeader.biYPelsPerMeter = 0;
  bi.bmiHeader.biClrUsed = 0;
  bi.bmiHeader.biClrImportant = 0;

  HWND hwnd;
  if (display_id == -1 || isPid == 0) {
    // 	screen = GetDC(NULL); /* Get entire screen */
    hwnd = GetDesktopWindow();
  } else {
    hwnd = (HWND)(uintptr)display_id;
  }
  screen = GetDC(hwnd);

  if (screen == NULL) {
    return NULL;
  }

  // Todo: Use DXGI
  screenMem = CreateCompatibleDC(screen);
  /* Get screen data in display device context. */
  dib = CreateDIBSection(screen, &bi, DIB_RGB_COLORS, &data, NULL, 0);

  /* Copy the data into a bitmap struct. */
  BOOL b =
      (screenMem == NULL) || SelectObject(screenMem, dib) == NULL ||
      !BitBlt(screenMem, (int)0, (int)0, (int)w, (int)h, screen, x, y, SRCCOPY);
  if (b) {
    /* Error copying data. */
    ReleaseDC(hwnd, screen);
    DeleteObject(dib);
    if (screenMem != NULL) {
      DeleteDC(screenMem);
    }

    return NULL;
  }

  bitmap =
      createMMBitmap_c(NULL, w, h, 4 * w, (uint8_t)bi.bmiHeader.biBitCount, 4);

  /* Copy the data to our pixel buffer. */
  if (bitmap != NULL) {
    bitmap->imageBuffer = malloc(bitmap->bytewidth * bitmap->height);
    memcpy(bitmap->imageBuffer, data, bitmap->bytewidth * bitmap->height);
  }

  ReleaseDC(hwnd, screen);
  DeleteObject(dib);
  DeleteDC(screenMem);

  return bitmap;
#endif
}

static inline MMRGBHex mmrgb_hex_at(MMBitmapRef bitmap, int32_t x, int32_t y) {
  return MMRGBHexAtPoint(bitmap, x, y);
}

#if defined(IS_LINUX)
// Always include the portal implementation on Linux so it can be used as
// a fallback even when Wayland support is not compiled in.
#include "screengrab_portal.c"
#if defined(ROBOTGO_USE_WAYLAND)
#include "screengrab_wayland_impl.c"
#include "screengrab_wayland.c"
#endif
#endif
