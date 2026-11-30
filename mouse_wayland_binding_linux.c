//go:build linux && cgo && wayland

#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif

#include <fcntl.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/un.h>
#include <unistd.h>
#include <wayland-client.h>

#include "mouse/wayland_binding.h"

static int rg_wl_endpoint_fd = -1;

static bool rg_wl_selected_path(char *path, size_t size) {
	const char *name = getenv("WAYLAND_DISPLAY");
	if (getenv("WAYLAND_SOCKET") != NULL || !name || !*name) { return false; }
	int n;
	if (*name == '/') {
		n = snprintf(path, size, "%s", name);
	} else {
		const char *root = getenv("XDG_RUNTIME_DIR");
		if (!root || *root != '/') { return false; }
		n = snprintf(path, size, "%s/%s", root, name);
	}
	return n > 0 && (size_t)n < size;
}

void rg_wl_unpin_endpoint(void) {
	if (rg_wl_endpoint_fd >= 0) { close(rg_wl_endpoint_fd); }
	rg_wl_endpoint_fd = -1;
}

/* Connecting to the pinned inode removes the race between checking a name
 * and connecting to its replacement. Keep the pin as long as the pointer:
 * its inode cannot be reused by an unrelated compositor in the meantime. */
struct wl_display *rg_wl_connect_endpoint(void) {
	struct sockaddr_un address = {.sun_family = AF_UNIX};
	struct stat st;
	if (rg_wl_selected_path(address.sun_path, sizeof(address.sun_path))) {
		rg_wl_endpoint_fd = open(address.sun_path, O_PATH | O_CLOEXEC);
		if (rg_wl_endpoint_fd >= 0 && fstat(rg_wl_endpoint_fd, &st) == 0 && S_ISSOCK(st.st_mode)) {
			snprintf(address.sun_path, sizeof(address.sun_path), "/proc/self/fd/%d", rg_wl_endpoint_fd);
			int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
			if (fd >= 0) {
				if (connect(fd, (struct sockaddr *)&address, sizeof(address)) == 0) {
					/* libwayland owns fd, including on failure. */
					struct wl_display *display = wl_display_connect_to_fd(fd);
					if (display) { return display; }
				} else {
					close(fd);
				}
			}
		}
		rg_wl_unpin_endpoint();
	}
	/* Inherited descriptors and environments without procfs retain legacy
	 * behavior; an unverified connection cannot be used for checked input. */
	return wl_display_connect(NULL);
}

bool rg_wl_endpoint_matches(bool connected) {
	if (getenv("WAYLAND_SOCKET") != NULL) { return false; }
	if (!connected) { return true; }
	struct stat selected, bound;
	char path[sizeof(((struct sockaddr_un *)0)->sun_path)];
	return rg_wl_endpoint_fd >= 0 && rg_wl_selected_path(path, sizeof(path)) &&
		stat(path, &selected) == 0 && fstat(rg_wl_endpoint_fd, &bound) == 0 &&
		selected.st_dev == bound.st_dev && selected.st_ino == bound.st_ino;
}
