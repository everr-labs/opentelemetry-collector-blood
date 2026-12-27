// Logs what every read of a TCP socket asks for and what every write hands over. macOS only.
#include <sys/socket.h>
#include <netinet/in.h>
#include <sys/uio.h>
#include <unistd.h>
#include <fcntl.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#include <errno.h>
static int out = -1;
static int is_tcp(int fd) { struct sockaddr_storage a; socklen_t n = sizeof a; int e = errno; int r = getpeername(fd, (struct sockaddr *)&a, &n) == 0 && a.ss_family == AF_INET; errno = e; return r; }
static int port(int fd, int peer) { struct sockaddr_in a; socklen_t n = sizeof a; int e = errno; if (peer) getpeername(fd, (struct sockaddr *)&a, &n); else getsockname(fd, (struct sockaddr *)&a, &n); errno = e; return (a.sin_port >> 8 & 255) | (a.sin_port & 255) << 8; }
static void say(char what, int fd, size_t asked, ssize_t got) {
  int e = errno; if (out < 0) { const char *p = getenv("SPY_OUT"); if (!p) return; out = open(p, O_WRONLY | O_CREAT | O_APPEND, 0644); }
  if (is_tcp(fd)) { char b[96]; int n = snprintf(b, sizeof b, "%c %d %d %zu %zd\n", what, port(fd, 0), port(fd, 1), asked, got); write(out, b, n); }
  errno = e; }
static ssize_t my_read(int fd, void *b, size_t n) { ssize_t r = read(fd, b, n); say('r', fd, n, r); return r; }
static ssize_t my_recv(int fd, void *b, size_t n, int f) { ssize_t r = recv(fd, b, n, f); say('r', fd, n, r); return r; }
static ssize_t my_write(int fd, const void *b, size_t n) { ssize_t r = write(fd, b, n); if (fd != out) say('w', fd, n, r); return r; }
static ssize_t my_send(int fd, const void *b, size_t n, int f) { ssize_t r = send(fd, b, n, f); say('w', fd, n, r); return r; }
static ssize_t my_writev(int fd, const struct iovec *v, int c) { ssize_t r = writev(fd, v, c); size_t n = 0; for (int i = 0; i < c; i++) n += v[i].iov_len; say('w', fd, n, r); return r; }
#define SWAP(a, b) __attribute__((used)) static struct { const void *n, *o; } swap_##b __attribute__((section("__DATA,__interpose"))) = { (const void *)a, (const void *)b };
SWAP(my_read, read) SWAP(my_recv, recv) SWAP(my_write, write) SWAP(my_send, send) SWAP(my_writev, writev)
