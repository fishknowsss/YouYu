#import "Protocol.h"
#import <CommonCrypto/CommonDigest.h>
#import <SystemConfiguration/SystemConfiguration.h>
#import <arpa/inet.h>
#import <errno.h>
#import <fcntl.h>
#import <ifaddrs.h>
#import <limits.h>
#import <libproc.h>
#import <mach-o/dyld.h>
#import <net/if.h>
#import <netinet/in.h>
#import <poll.h>
#import <signal.h>
#import <spawn.h>
#import <sys/proc.h>
#import <sys/socket.h>
#import <sys/stat.h>
#import <sys/un.h>
#import <sys/wait.h>
#import <unistd.h>

#ifndef YY_MIHOMO_SHA256
#error "YY_MIHOMO_SHA256 must be defined at compile time"
#endif
#ifndef YY_MIHOMO_SIZE
#error "YY_MIHOMO_SIZE must be defined at compile time"
#endif

static BOOL decodeHexSha256(const char *hex, uint8_t out[CC_SHA256_DIGEST_LENGTH]) {
  if (!hex || strlen(hex) != CC_SHA256_DIGEST_LENGTH * 2)
    return NO;
  for (size_t i = 0; i < CC_SHA256_DIGEST_LENGTH; i++) {
    uint8_t byte = 0;
    for (int n = 0; n < 2; n++) {
      char c = hex[i * 2 + n];
      uint8_t val = 0;
      if (c >= '0' && c <= '9')
        val = (uint8_t)(c - '0');
      else if (c >= 'a' && c <= 'f')
        val = (uint8_t)(c - 'a' + 10);
      else if (c >= 'A' && c <= 'F')
        val = (uint8_t)(c - 'A' + 10);
      else
        return NO;
      byte = (uint8_t)((byte << 4) | val);
    }
    out[i] = byte;
  }
  return YES;
}

// A running service obtains the bundle from its authenticated XPC peer.
// --check-core validates the original bundle without making an XPC connection.
static BOOL openBundledMihomo(pid_t peer, int *outFd, NSString **outPath, NSString **outError) {
  char resolved[PROC_PIDPATHINFO_MAXSIZE];
  if (peer > 0) {
    if (proc_pidpath(peer, resolved, sizeof(resolved)) <= 0) {
      if (outError) *outError = @"无法定位正在运行的 YouYu";
      return NO;
    }
  } else {
    uint32_t bufSize = PATH_MAX;
    NSMutableData *rawBuf = [NSMutableData dataWithLength:bufSize];
    if (_NSGetExecutablePath(rawBuf.mutableBytes, &bufSize) != 0) {
      rawBuf = [NSMutableData dataWithLength:bufSize];
      if (_NSGetExecutablePath(rawBuf.mutableBytes, &bufSize) != 0) {
        if (outError) *outError = @"无法解析 TUN 服务路径";
        return NO;
      }
    }
    if (!realpath((const char *)rawBuf.bytes, resolved)) {
      if (outError) *outError = @"无法规范化 TUN 服务路径";
      return NO;
    }
  }
  NSString *selfPath = [NSString stringWithUTF8String:resolved];
  NSString *suffix = peer > 0 ? @"/MacOS/YouYu" : @"/Library/LaunchServices/" YYService;
  if (![selfPath hasSuffix:[@"/Contents" stringByAppendingString:suffix]]) {
    if (outError) *outError = @"TUN 服务不在合法应用包目录内";
    return NO;
  }
  NSString *contentsDir = [selfPath substringToIndex:selfPath.length - suffix.length];

  int contentsFd = open(contentsDir.fileSystemRepresentation,
                        O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
  if (contentsFd < 0) {
    if (outError) *outError = @"无法安全打开应用 Contents 目录";
    return NO;
  }
  int resFd = openat(contentsFd, "Resources",
                     O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
  close(contentsFd);
  if (resFd < 0) {
    if (outError) *outError = @"无法安全打开应用 Resources 目录";
    return NO;
  }
  int srcFd = openat(resFd, "mihomo", O_RDONLY | O_NONBLOCK | O_NOFOLLOW | O_CLOEXEC);
  close(resFd);
  if (srcFd < 0) {
    if (outError) *outError = @"无法安全打开应用内核文件";
    return NO;
  }
  struct stat st = {0};
  if (fstat(srcFd, &st) != 0 || !S_ISREG(st.st_mode) ||
      (st.st_mode & S_IWOTH) != 0 || (uint64_t)st.st_size != (uint64_t)YY_MIHOMO_SIZE) {
    close(srcFd);
    if (outError) *outError = @"应用内核属性或大小校验失败";
    return NO;
  }
  *outFd = srcFd;
  if (outPath) {
    *outPath = [[contentsDir stringByAppendingPathComponent:@"Resources"]
        stringByAppendingPathComponent:@"mihomo"];
  }
  return YES;
}

static BOOL verifyCoreSignature(NSString *path, NSString **outError) {
  NSString *reqStr = YYRequirement(@"mihomo", @YY_MIHOMO_CDHASH);
  if (!reqStr) return NO;
  SecRequirementRef requirement = NULL;
  OSStatus reqStatus = SecRequirementCreateWithString(
      (__bridge CFStringRef)reqStr, kSecCSDefaultFlags, &requirement);
  if (reqStatus != errSecSuccess || !requirement) {
    if (outError) *outError = @"内核签名规则无效";
    return NO;
  }
  SecStaticCodeRef staticCode = NULL;
  NSURL *url = [NSURL fileURLWithPath:path];
  OSStatus codeStatus =
      SecStaticCodeCreateWithPath((__bridge CFURLRef)url, kSecCSDefaultFlags, &staticCode);
  if (codeStatus != errSecSuccess || !staticCode) {
    CFRelease(requirement);
    if (outError) *outError = @"无法读取内核代码签名";
    return NO;
  }
  OSStatus validStatus = SecStaticCodeCheckValidityWithErrors(
      staticCode, kSecCSDefaultFlags, requirement, NULL);
  CFRelease(staticCode);
  CFRelease(requirement);
  if (validStatus != errSecSuccess) {
    if (outError) *outError = @"内核代码签名校验失败";
    return NO;
  }
  return YES;
}

// Streams Contents/Resources/mihomo in one pass to compute SHA-256 and, when
// destExe is set, write into a root-owned 0700 directory so execution is free
// from TOCTOU tampering.
static BOOL stageAndVerifyCore(NSString *destExe, pid_t peer, NSString **outError) {
  uint8_t expected[CC_SHA256_DIGEST_LENGTH];
  if (!decodeHexSha256(YY_MIHOMO_SHA256, expected)) {
    if (outError) *outError = @"内置内核校验摘要配置无效";
    return NO;
  }
  int srcFd = -1;
  NSString *sourcePath = nil;
  if (!openBundledMihomo(peer, &srcFd, &sourcePath, outError))
    return NO;

  int dstFd = -1;
  if (destExe) {
    dstFd = open(destExe.fileSystemRepresentation,
                 O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (dstFd < 0) {
      close(srcFd);
      if (outError) *outError = @"无法创建隔离内核文件";
      return NO;
    }
  }

  CC_SHA256_CTX ctx;
  CC_SHA256_Init(&ctx);
  uint8_t buf[65536];
  uint64_t total = 0;
  BOOL ioOK = YES;
  for (;;) {
    ssize_t n = read(srcFd, buf, sizeof(buf));
    if (n < 0) {
      if (errno == EINTR)
        continue;
      ioOK = NO;
      break;
    }
    if (n == 0)
      break;
    total += (uint64_t)n;
    if (total > (uint64_t)YY_MIHOMO_SIZE) {
      ioOK = NO;
      break;
    }
    CC_SHA256_Update(&ctx, buf, (CC_LONG)n);
    if (dstFd >= 0) {
      ssize_t written = 0;
      while (written < n) {
        ssize_t w = write(dstFd, buf + written, (size_t)(n - written));
        if (w < 0) {
          if (errno == EINTR)
            continue;
          ioOK = NO;
          break;
        }
        written += w;
      }
      if (!ioOK)
        break;
    }
  }
  close(srcFd);
  if (dstFd >= 0) {
    if (close(dstFd) != 0)
      ioOK = NO;
  }

  if (!ioOK || total != (uint64_t)YY_MIHOMO_SIZE) {
    if (destExe) unlink(destExe.fileSystemRepresentation);
    if (outError) *outError = @"内核读取或长度校验失败";
    return NO;
  }
  uint8_t digest[CC_SHA256_DIGEST_LENGTH];
  CC_SHA256_Final(digest, &ctx);
  if (timingsafe_bcmp(digest, expected, CC_SHA256_DIGEST_LENGTH) != 0) {
    if (destExe) unlink(destExe.fileSystemRepresentation);
    if (outError) *outError = @"内核 SHA256 校验不匹配";
    return NO;
  }
  NSString *targetForSig = destExe ?: sourcePath;
  if (!verifyCoreSignature(targetForSig, outError)) {
    if (destExe) unlink(destExe.fileSystemRepresentation);
    return NO;
  }
  if (destExe && chmod(destExe.fileSystemRepresentation, 0700) != 0) {
    unlink(destExe.fileSystemRepresentation);
    if (outError) *outError = @"无法设置隔离内核权限";
    return NO;
  }
  return YES;
}

static BOOL isProcessAlive(pid_t pid) {
  if (pid <= 0)
    return NO;
  struct proc_bsdinfo bsd = {0};
  if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &bsd, sizeof(bsd)) != (int)sizeof(bsd))
    return NO;
  return bsd.pbi_status != SZOMB;
}

static BOOL expectedMihomoPathForPeer(pid_t peerPid, char outPath[PATH_MAX]) {
  char peerRaw[PROC_PIDPATHINFO_MAXSIZE];
  if (peerPid <= 0 || proc_pidpath(peerPid, peerRaw, sizeof(peerRaw)) <= 0)
    return NO;
  NSString *peerPath = [NSString stringWithUTF8String:peerRaw];
  NSString *suffix = @"/MacOS/YouYu";
  if (![peerPath hasSuffix:[@"/Contents" stringByAppendingString:suffix]])
    return NO;
  NSString *contentsDir =
      [peerPath substringToIndex:peerPath.length - suffix.length];
  NSString *candidate = [[contentsDir stringByAppendingPathComponent:@"Resources"]
      stringByAppendingPathComponent:@"mihomo"];
  struct stat candSt = {0};
  if (lstat(candidate.fileSystemRepresentation, &candSt) != 0 ||
      !S_ISREG(candSt.st_mode))
    return NO;
  return realpath(candidate.fileSystemRepresentation, outPath) != NULL;
}

// Verify childPid is a live direct child of the authenticated XPC peer running
// under the same user, matching the expected bundled mihomo executable, and
// listening on mixedPort (TCP+UDP, loopback or AllowLan wildcard) and dnsPort
// (UDP on 127.0.0.1 only).
static BOOL verifyTargetOwnership(pid_t peerPid, uid_t peerUid, pid_t childPid,
                                  int mixedPort, int dnsPort,
                                  const char *expectedExePath) {
  if (peerPid <= 0 || childPid <= 0 || childPid == peerPid)
    return NO;
  if (mixedPort < 1024 || mixedPort > 65535 || dnsPort < 1024 ||
      dnsPort > 65535 || mixedPort == dnsPort)
    return NO;
  struct proc_bsdinfo bsd = {0};
  if (proc_pidinfo(childPid, PROC_PIDTBSDINFO, 0, &bsd, sizeof(bsd)) !=
      (int)sizeof(bsd))
    return NO;
  if (bsd.pbi_status == SZOMB || (pid_t)bsd.pbi_ppid != peerPid ||
      bsd.pbi_uid != peerUid)
    return NO;

  if (expectedExePath && expectedExePath[0] != '\0') {
    char childRaw[PROC_PIDPATHINFO_MAXSIZE];
    char childReal[PATH_MAX];
    char expectedReal[PATH_MAX];
    if (proc_pidpath(childPid, childRaw, sizeof(childRaw)) <= 0 ||
        !realpath(childRaw, childReal) ||
        !realpath(expectedExePath, expectedReal) ||
        strcmp(childReal, expectedReal) != 0)
      return NO;
    struct stat childSt = {0}, expectedSt = {0};
    if (lstat(expectedReal, &expectedSt) != 0 || !S_ISREG(expectedSt.st_mode) ||
        stat(childReal, &childSt) != 0 ||
        childSt.st_dev != expectedSt.st_dev || childSt.st_ino != expectedSt.st_ino)
      return NO;
  }

  int size = proc_pidinfo(childPid, PROC_PIDLISTFDS, 0, NULL, 0);
  if (size <= 0 || size > 1024 * 1024)
    return NO;
  size += 16 * (int)sizeof(struct proc_fdinfo);
  struct proc_fdinfo *fds = malloc((size_t)size);
  if (!fds)
    return NO;
  int n = proc_pidinfo(childPid, PROC_PIDLISTFDS, 0, fds, size);
  int mask = 0;
  for (int i = 0; i < n / (int)sizeof(*fds) && mask != 7; ++i) {
    if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET)
      continue;
    struct socket_fdinfo info;
    if (proc_pidfdinfo(childPid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &info,
                       sizeof(info)) != (int)sizeof(info))
      continue;
    struct socket_info *s = &info.psi;
    if (s->soi_family != AF_INET && s->soi_family != AF_INET6)
      continue;
    const struct in_sockinfo *in = NULL;
    if (s->soi_kind == SOCKINFO_TCP &&
        s->soi_proto.pri_tcp.tcpsi_state == TSI_S_LISTEN) {
      in = &s->soi_proto.pri_tcp.tcpsi_ini;
    } else if (s->soi_kind == SOCKINFO_IN && s->soi_protocol == IPPROTO_UDP) {
      in = &s->soi_proto.pri_in;
    } else {
      continue;
    }
    BOOL isLoopback4 =
        (s->soi_family == AF_INET &&
         ntohl(in->insi_laddr.ina_46.i46a_addr4.s_addr) == INADDR_LOOPBACK);
    BOOL isWildcard =
        (s->soi_family == AF_INET &&
         ntohl(in->insi_laddr.ina_46.i46a_addr4.s_addr) == INADDR_ANY) ||
        (s->soi_family == AF_INET6 &&
         IN6_IS_ADDR_UNSPECIFIED(&in->insi_laddr.ina_6));
    int port = (int)ntohs((uint16_t)in->insi_lport);
    if (s->soi_kind == SOCKINFO_TCP) {
      if ((isLoopback4 || isWildcard) && port == mixedPort)
        mask |= 1;
    } else {
      if ((isLoopback4 || isWildcard) && port == mixedPort)
        mask |= 2;
      if (isLoopback4 && port == dnsPort)
        mask |= 4;
    }
  }
  free(fds);
  return mask == 7;
}

static BOOL isPipeClosed(int fd) {
  if (fd < 0)
    return NO;
  struct pollfd pfd = {.fd = fd, .events = POLLIN};
  int r = poll(&pfd, 1, 0);
  if (r < 0)
    return errno != EINTR;
  if (r == 0)
    return NO;
  if (pfd.revents & (POLLHUP | POLLERR | POLLNVAL))
    return YES;
  if (pfd.revents & POLLIN) {
    char buf[64];
    ssize_t n = read(fd, buf, sizeof(buf));
    if (n == 0 || (n < 0 && errno != EAGAIN && errno != EINTR))
      return YES;
  }
  return NO;
}

// Only the unprivileged engine handles subscriptions. The privileged relay
// has one fixed route and DNS forwarder to that engine and no API for loading
// files, URLs, or health interventions.
static NSString *configForPorts(int mixedPort, int dnsPort, NSString *device) {
  return [NSString
      stringWithFormat:
          @"mode: rule\nipv6: true\nallow-lan: false\nlog-level: warning\n"
           "find-process-mode: off\ngeo-auto-update: false\n"
           "external-controller-unix: control.sock\ntun:\n  device: %@\n  "
           "enable: true\n  stack: system\n  auto-route: true\n  "
           "auto-detect-interface: true\n  strict-route: true\n  "
           "dns-hijack: [\"any:53\", \"tcp://any:53\"]\n"
           "dns:\n  enable: true\n  enhanced-mode: redir-host\n  "
           "nameserver: [\"udp://127.0.0.1:%d\"]\n"
           "proxies:\n  - { name: Local, type: socks5, server: 127.0.0.1, "
           "port: %d, udp: true }\nrules:\n  - MATCH,Local\n",
          device, dnsPort, mixedPort];
}
static BOOL controllerReady(NSString *dir) {
  NSString *path = [dir stringByAppendingPathComponent:@"control.sock"];
  int fd = socket(AF_UNIX, SOCK_STREAM, 0);
  if (fd < 0)
    return NO;
  struct sockaddr_un addr = {0};
  addr.sun_family = AF_UNIX;
  strlcpy(addr.sun_path, path.fileSystemRepresentation, sizeof(addr.sun_path));
  struct timeval timeout = {.tv_sec = 1};
  setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
  int noSig = 1;
  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &noSig, sizeof(noSig));
  BOOL ok = NO;
  if (connect(fd, (struct sockaddr *)&addr, sizeof(addr)) == 0) {
    const char *req = "GET /configs HTTP/1.0\r\nHost: localhost\r\n\r\n";
    if (write(fd, req, strlen(req)) == (ssize_t)strlen(req)) {
      NSMutableData *data = [NSMutableData data];
      char buf[4096];
      ssize_t n;
      while (data.length < 131072 && (n = read(fd, buf, sizeof(buf))) > 0)
        [data appendBytes:buf length:n];
      NSData *delimiter = [@"\r\n\r\n" dataUsingEncoding:NSASCIIStringEncoding];
      NSRange boundary = [data rangeOfData:delimiter
                                   options:0
                                     range:NSMakeRange(0, data.length)];
      if (boundary.location != NSNotFound) {
        NSData *body = [data
            subdataWithRange:NSMakeRange(NSMaxRange(boundary),
                                         data.length - NSMaxRange(boundary))];
        NSDictionary *cfg = [NSJSONSerialization JSONObjectWithData:body
                                                            options:0
                                                              error:nil];
        id tun = [cfg isKindOfClass:NSDictionary.class] ? cfg[@"tun"] : nil;
        id enabled = [tun isKindOfClass:NSDictionary.class] ? tun[@"enable"] : nil;
        ok = [enabled respondsToSelector:@selector(boolValue)] &&
             [enabled boolValue];
      }
    }
  }
  close(fd);
  return ok;
}
static BOOL interfaceReady(NSString *device) {
  struct ifaddrs *interfaces = NULL;
  if (getifaddrs(&interfaces) != 0)
    return NO;
  BOOL ready = NO;
  for (struct ifaddrs *i = interfaces; i; i = i->ifa_next) {
    if (i->ifa_addr && i->ifa_addr->sa_family == AF_INET &&
        (i->ifa_flags & IFF_UP) && !strcmp(i->ifa_name, device.UTF8String)) {
      ready = YES;
      break;
    }
  }
  freeifaddrs(interfaces);
  return ready;
}
static BOOL isConsoleUser(uid_t uid) {
  uid_t console = (uid_t)-1;
  CFStringRef name = SCDynamicStoreCopyConsoleUser(NULL, &console, NULL);
  if (name)
    CFRelease(name);
  return console != 0 && console != (uid_t)-1 && uid == console;
}

static NSString *const grantsPath = @"/Library/PrivilegedHelperTools/studio.youyu.mac.tunnel.v3/hosts";

static NSArray<NSString *> *authorizedHosts(void) {
  NSString *data = [NSString stringWithContentsOfFile:grantsPath encoding:NSASCIIStringEncoding error:nil];
  NSArray *hosts = [[data stringByTrimmingCharactersInSet:NSCharacterSet.newlineCharacterSet] componentsSeparatedByString:@"\n"];
  if (hosts.count < 1 || hosts.count > 2) return nil;
  for (NSString *host in hosts)
    if (!YYRequirement(YYHost, host)) return nil;
  return hosts;
}

@interface Session : NSObject <YYTunnel>
@property(nonatomic) pid_t child;
@property(nonatomic) pid_t peer;
@property(nonatomic) uid_t peerUid;
@property(nonatomic) pid_t targetPid;
@property(nonatomic) int childPipeWriteFd;
@property(nonatomic, copy) NSString *device;
@property(nonatomic, copy) NSString *directory;
@property(nonatomic, strong) dispatch_queue_t queue;
@property(nonatomic, strong) dispatch_source_t peerWatch;
@property(nonatomic, strong) dispatch_source_t targetWatch;
@property(nonatomic, strong) dispatch_source_t childWatch;
@property(nonatomic, strong) dispatch_source_t pipeWatch;
@property(nonatomic, strong) dispatch_source_t livenessTimer;
@property(nonatomic, copy) void (^onPeerGone)(void);
@property(nonatomic) BOOL closed;
@property(nonatomic) BOOL rotateGrant;
- (void)startPeerWatch;
- (void)invalidate;
@end
@implementation Session
- (instancetype)init {
  if ((self = [super init])) {
    _queue = dispatch_queue_create("studio.youyu.tunnel.session",
                                   DISPATCH_QUEUE_SERIAL);
    _childPipeWriteFd = -1;
  }
  return self;
}
- (void)dealloc {
  if (_childPipeWriteFd >= 0) {
    close(_childPipeWriteFd);
    _childPipeWriteFd = -1;
  }
}
- (void)stopPeerWatch {
  if (self.peerWatch) {
    dispatch_source_cancel(self.peerWatch);
    self.peerWatch = nil;
  }
}
- (void)stopRelayWatchdogs {
  if (self.livenessTimer) {
    dispatch_source_cancel(self.livenessTimer);
    self.livenessTimer = nil;
  }
  if (self.pipeWatch) {
    dispatch_source_cancel(self.pipeWatch);
    self.pipeWatch = nil;
  }
  if (self.targetWatch) {
    dispatch_source_cancel(self.targetWatch);
    self.targetWatch = nil;
  }
  if (self.childWatch) {
    dispatch_source_cancel(self.childWatch);
    self.childWatch = nil;
  }
}
- (void)startPeerWatch {
  dispatch_async(self.queue, ^{
    if (self.closed || self.peer <= 0 || self.peerWatch)
      return;
    pid_t peerPid = self.peer;
    dispatch_source_t src = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_PROC, (uintptr_t)peerPid, DISPATCH_PROC_EXIT,
        self.queue);
    if (!src)
      return;
    __weak Session *weakSelf = self;
    dispatch_source_set_event_handler(src, ^{
      Session *strong = weakSelf;
      if (!strong)
        return;
      strong.closed = YES;
      [strong cleanup];
      [strong stopPeerWatch];
      void (^cb)(void) = strong.onPeerGone;
      strong.onPeerGone = nil;
      if (cb)
        cb();
    });
    self.peerWatch = src;
    dispatch_resume(src);
    if (!isProcessAlive(peerPid)) {
      self.closed = YES;
      [self cleanup];
      [self stopPeerWatch];
      void (^cb)(void) = self.onPeerGone;
      self.onPeerGone = nil;
      if (cb)
        cb();
    }
  });
}
- (void)installRelayWatchdogsWithPipeFd:(int)watchFd {
  __weak Session *weakSelf = self;
  if (watchFd >= 0) {
    dispatch_source_t pipeSrc = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_READ, (uintptr_t)watchFd, 0, self.queue);
    if (pipeSrc) {
      dispatch_source_set_event_handler(pipeSrc, ^{
        char buf[64];
        for (;;) {
          ssize_t n = read(watchFd, buf, sizeof(buf));
          if (n > 0)
            continue;
          if (n < 0 && errno == EINTR)
            continue;
          if (n < 0 && errno == EAGAIN)
            return;
          Session *strong = weakSelf;
          if (strong)
            [strong cleanup];
          return;
        }
      });
      dispatch_source_set_cancel_handler(pipeSrc, ^{
        close(watchFd);
      });
      self.pipeWatch = pipeSrc;
      dispatch_resume(pipeSrc);
    } else {
      close(watchFd);
    }
  }
  if (self.targetPid > 0) {
    dispatch_source_t targetSrc = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_PROC, (uintptr_t)self.targetPid, DISPATCH_PROC_EXIT,
        self.queue);
    if (targetSrc) {
      dispatch_source_set_event_handler(targetSrc, ^{
        Session *strong = weakSelf;
        if (strong)
          [strong cleanup];
      });
      self.targetWatch = targetSrc;
      dispatch_resume(targetSrc);
    }
  }
  if (self.child > 0) {
    dispatch_source_t childSrc = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_PROC, (uintptr_t)self.child, DISPATCH_PROC_EXIT,
        self.queue);
    if (childSrc) {
      dispatch_source_set_event_handler(childSrc, ^{
        Session *strong = weakSelf;
        if (strong)
          [strong cleanup];
      });
      self.childWatch = childSrc;
      dispatch_resume(childSrc);
    }
  }
  dispatch_source_t timer = dispatch_source_create(
      DISPATCH_SOURCE_TYPE_TIMER, 0, 0, self.queue);
  if (timer) {
    dispatch_source_set_timer(
        timer, dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC),
        2 * NSEC_PER_SEC, 200 * NSEC_PER_MSEC);
    dispatch_source_set_event_handler(timer, ^{
      Session *strong = weakSelf;
      if (!strong || strong.child <= 0)
        return;
      int status = 0;
      if (!isProcessAlive(strong.peer) || !isProcessAlive(strong.targetPid) ||
          waitpid(strong.child, &status, WNOHANG) != 0) {
        [strong cleanup];
      }
    });
    self.livenessTimer = timer;
    dispatch_resume(timer);
  }
}
- (void)cleanup {
  [self stopRelayWatchdogs];
  if (self.childPipeWriteFd >= 0) {
    close(self.childPipeWriteFd);
    self.childPipeWriteFd = -1;
  }
  if (self.child > 0) {
    int status = 0;
    pid_t pid = self.child;
    if (waitpid(pid, &status, WNOHANG) == 0) {
      kill(pid, SIGTERM);
      for (int i = 0; i < 50 && waitpid(pid, &status, WNOHANG) == 0; i++)
        usleep(20000);
      if (waitpid(pid, &status, WNOHANG) == 0) {
        kill(pid, SIGKILL);
        waitpid(pid, &status, 0);
      }
    }
    self.child = 0;
  }
  self.targetPid = 0;
  if (self.directory) {
    [[NSFileManager defaultManager] removeItemAtPath:self.directory error:nil];
    self.directory = nil;
  }
}
// Only the already authenticated updater calls this after verifying the signed
// release and its separate host grant. Keep one predecessor for rollback.
- (void)approveSuccessor:(NSString *)hash reply:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    NSString *current = authorizedHosts().lastObject;
    if (self.closed || self.child > 0 || !isConsoleUser(self.peerUid) || !current ||
        ![hash isKindOfClass:NSString.class] || !YYRequirement(YYHost, hash)) {
      reply(@"无法接续 TUN 授权");
      return;
    }
    NSString *next = [NSString stringWithFormat:@"%@\n%@\n", current, hash];
    if (![next writeToFile:grantsPath atomically:YES encoding:NSASCIIStringEncoding error:nil] ||
        chmod(grantsPath.fileSystemRepresentation, 0644) != 0) {
      reply(@"无法保存 TUN 授权");
      return;
    }
    self.rotateGrant = YES;
    reply(@"");
  });
}
- (void)probe:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    reply(!self.closed && isConsoleUser(self.peerUid) ? @"" : @"请在当前登录账户中开启 TUN");
  });
}
- (void)start:(int)mixedPort
      dnsPort:(int)dnsPort
     childPid:(int)childPid
 livenessPipe:(NSFileHandle *)livenessPipe
        reply:(void (^)(NSString *))reply {
  int watchFd = -1;
  if (livenessPipe) {
    int raw = livenessPipe.fileDescriptor;
    if (raw >= 0) {
      watchFd = dup(raw);
      if (watchFd >= 0) {
        fcntl(watchFd, F_SETFD, FD_CLOEXEC);
        fcntl(watchFd, F_SETFL, O_NONBLOCK);
      }
    }
  }
  dispatch_async(self.queue, ^{
    int localWatchFd = watchFd;
    if (localWatchFd < 0) {
      reply(@"缺少 TUN 存活监测通道");
      return;
    }
    char expectedExe[PATH_MAX];
    if (self.closed || self.child > 0 || !isConsoleUser(self.peerUid) ||
        !expectedMihomoPathForPeer(self.peer, expectedExe) ||
        !verifyTargetOwnership(self.peer, self.peerUid, (pid_t)childPid,
                               mixedPort, dnsPort, expectedExe)) {
      close(localWatchFd);
      reply(@"TUN 会话、目标进程或端口无效");
      return;
    }
    NSString *device = nil;
    for (int slot = 30; slot < 250; slot++) {
      NSString *candidate = [NSString stringWithFormat:@"utun%d", slot];
      if (!if_nametoindex(candidate.UTF8String)) {
        device = candidate;
        break;
      }
    }
    if (!device) {
      if (localWatchFd >= 0)
        close(localWatchFd);
      reply(@"没有可用的系统隧道接口");
      return;
    }
    self.device = device;
    char path[] = "/private/var/run/youyu-tun.XXXXXX";
    if (!mkdtemp(path)) {
      if (localWatchFd >= 0)
        close(localWatchFd);
      reply(@"无法创建 TUN 工作目录");
      return;
    }
    self.directory = [NSString stringWithUTF8String:path];
    NSString *exe = [self.directory stringByAppendingPathComponent:@"mihomo"];
    NSString *cfg =
        [self.directory stringByAppendingPathComponent:@"config.yaml"];
    NSString *coreError = nil;
    if (self.peer <= 0 || !stageAndVerifyCore(exe, self.peer, &coreError) ||
        ![configForPorts(mixedPort, dnsPort, device)
            writeToFile:cfg
             atomically:YES
               encoding:NSUTF8StringEncoding
                  error:nil]) {
      if (localWatchFd >= 0)
        close(localWatchFd);
      [self cleanup];
      reply(coreError ?: @"无法准备 TUN 内核");
      return;
    }
    int childPipe[2] = {-1, -1};
    if (pipe(childPipe) != 0) {
      if (localWatchFd >= 0)
        close(localWatchFd);
      [self cleanup];
      reply(@"无法创建 TUN 子进程监测通道");
      return;
    }
    fcntl(childPipe[0], F_SETFD, FD_CLOEXEC);
    fcntl(childPipe[1], F_SETFD, FD_CLOEXEC);
    if (childPipe[0] <= 3) {
      int moved = fcntl(childPipe[0], F_DUPFD_CLOEXEC, 4);
      close(childPipe[0]);
      if (moved < 0) {
        close(childPipe[1]);
        if (localWatchFd >= 0)
          close(localWatchFd);
        [self cleanup];
        reply(@"无法配置 TUN 子进程监测通道");
        return;
      }
      childPipe[0] = moved;
    }
    posix_spawn_file_actions_t actions;
    posix_spawn_file_actions_init(&actions);
    posix_spawn_file_actions_addchdir_np(&actions, path);
    posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0);
    posix_spawn_file_actions_addopen(&actions, 1, "/dev/null", O_WRONLY, 0);
    posix_spawn_file_actions_adddup2(&actions, 1, 2);
    posix_spawn_file_actions_adddup2(&actions, childPipe[0], 3);
    posix_spawnattr_t attr;
    posix_spawnattr_init(&attr);
    posix_spawnattr_setflags(&attr, POSIX_SPAWN_CLOEXEC_DEFAULT);
    char *env[] = {"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "GOMEMLIMIT=48MiB",
                   "GOGC=50", "YOUYU_PARENT_PIPE=1", NULL};
    char *args[] = {(char *)exe.fileSystemRepresentation, "-d", path, "-f",
                    (char *)cfg.fileSystemRepresentation, NULL};
    pid_t pid = 0;
    int result = posix_spawn(&pid, args[0], &actions, &attr, args, env);
    posix_spawnattr_destroy(&attr);
    posix_spawn_file_actions_destroy(&actions);
    close(childPipe[0]);
    if (result == 0) {
      self.childPipeWriteFd = childPipe[1];
      self.child = pid;
      self.targetPid = (pid_t)childPid;
      for (int i = 0; i < 80; i++) {
        int status = 0;
        if (waitpid(pid, &status, WNOHANG) != 0) {
          self.child = 0;
          break;
        }
        if (self.closed || !isProcessAlive(self.peer) ||
            !isProcessAlive((pid_t)childPid) || isPipeClosed(localWatchFd)) {
          break;
        }
        if (interfaceReady(device) && controllerReady(self.directory)) {
          [self installRelayWatchdogsWithPipeFd:localWatchFd];
          localWatchFd = -1;
          if (!isProcessAlive(self.peer) || !isProcessAlive((pid_t)childPid)) {
            [self cleanup];
            reply(@"宿主进程已退出，已撤销本次连接");
            return;
          }
          reply(@"");
          return;
        }
        usleep(100000);
      }
    } else {
      close(childPipe[1]);
    }
    if (localWatchFd >= 0)
      close(localWatchFd);
    [self cleanup];
    reply(@"未能建立系统隧道，已撤销本次连接");
  });
}
- (void)status:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    int status = 0;
    if (self.child > 0 && waitpid(self.child, &status, WNOHANG) == 0 &&
        isProcessAlive(self.targetPid) && interfaceReady(self.device)) {
      reply(@"");
      return;
    }
    [self cleanup];
    reply(@"系统隧道已断开");
  });
}
- (void)stop:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    [self cleanup];
    reply(@"");
  });
}
- (void)invalidate {
  dispatch_async(self.queue, ^{
    self.closed = YES;
    [self cleanup];
    [self stopPeerWatch];
  });
}
@end

@interface Listener : NSObject <NSXPCListenerDelegate>
@property(nonatomic, copy) NSString *hostRequirement;
@property(nonatomic, strong) NSXPCConnection *owner;
@property(nonatomic, strong) Session *activeSession;
- (void)shutdownActiveSessionSync;
@end
@implementation Listener
- (void)shutdownActiveSessionSync {
  Session *session = nil;
  @synchronized(self) {
    session = self.activeSession;
    self.activeSession = nil;
    self.owner = nil;
  }
  if (session) {
    dispatch_sync(session.queue, ^{
      session.closed = YES;
      [session cleanup];
      [session stopPeerWatch];
    });
  }
}
- (BOOL)listener:(NSXPCListener *)listener
    shouldAcceptNewConnection:(NSXPCConnection *)peer {
  NSString *requirement = self.hostRequirement;
  if (!requirement || !isConsoleUser(peer.effectiveUserIdentifier) || peer.processIdentifier <= 0)
    return NO;
  Session *session = [Session new];
  session.peer = peer.processIdentifier;
  session.peerUid = peer.effectiveUserIdentifier;
  @synchronized(self) {
    if (self.owner)
      return NO;
    self.owner = peer;
    self.activeSession = session;
  }
  [peer setCodeSigningRequirement:requirement];
  peer.exportedInterface =
      [NSXPCInterface interfaceWithProtocol:@protocol(YYTunnel)];
  peer.exportedObject = session;
  __weak NSXPCConnection *weakPeer = peer;
  void (^releaseOwner)(void) = ^{
    @synchronized(self) {
      if (self.owner == weakPeer) {
        self.owner = nil;
        if (self.activeSession.rotateGrant) _exit(0); // launchd reloads the exact requirements on demand.
        self.activeSession = nil;
      }
    }
  };
  session.onPeerGone = ^{
    releaseOwner();
    [weakPeer invalidate];
  };
  peer.interruptionHandler = ^{
    [session invalidate];
    dispatch_async(session.queue, releaseOwner);
    [weakPeer invalidate];
  };
  peer.invalidationHandler = ^{
    [session invalidate];
    dispatch_async(session.queue, releaseOwner);
  };
  [session startPeerWatch];
  [peer resume];
  return YES;
}
@end
int main(int argc, const char *argv[]) {
  @autoreleasepool {
    if (argc == 2 && strcmp(argv[1], "--check-config") == 0) {
      printf("%s", configForPorts(12345, 12346, @"utun30").UTF8String);
      return 0;
    }
    if (argc == 2 && strcmp(argv[1], "--check-core") == 0) {
      NSString *err = nil;
      if (!stageAndVerifyCore(nil, 0, &err)) {
        fprintf(stderr, "%s\n", (err ?: @"TUN 内核校验失败").UTF8String);
        return 1;
      }
      printf("ok\n");
      return 0;
    }
    if ((argc == 6 || argc == 7) && strcmp(argv[1], "--check-target") == 0) {
      pid_t peerPid = (pid_t)atoi(argv[2]);
      pid_t childPid = (pid_t)atoi(argv[3]);
      int mixedPort = atoi(argv[4]);
      int dnsPort = atoi(argv[5]);
      const char *expectedExe = (argc == 7) ? argv[6] : NULL;
      return verifyTargetOwnership(peerPid, geteuid(), childPid, mixedPort,
                                   dnsPort, expectedExe)
                 ? 0
                 : 1;
    }
    if (argc == 3 && strcmp(argv[1], "--check-watchdog") == 0) {
      pid_t targetPid = (pid_t)atoi(argv[2]);
      if (targetPid <= 0) return 1;
      Session *session = [Session new];
      session.peer = targetPid;
      dispatch_semaphore_t done = dispatch_semaphore_create(0);
      session.onPeerGone = ^{
        dispatch_semaphore_signal(done);
      };
      [session startPeerWatch];
      int pipeFd = dup(STDIN_FILENO);
      if (pipeFd >= 0) {
        fcntl(pipeFd, F_SETFL, O_NONBLOCK);
        dispatch_source_t pipeSrc = dispatch_source_create(
            DISPATCH_SOURCE_TYPE_READ, (uintptr_t)pipeFd, 0, session.queue);
        if (pipeSrc) {
          dispatch_source_set_event_handler(pipeSrc, ^{
            char buf[64];
            ssize_t n = read(pipeFd, buf, sizeof(buf));
            if (n == 0 || (n < 0 && errno != EAGAIN && errno != EINTR)) {
              dispatch_source_cancel(pipeSrc);
              dispatch_semaphore_signal(done);
            }
          });
          dispatch_source_set_cancel_handler(pipeSrc, ^{ close(pipeFd); });
          dispatch_resume(pipeSrc);
        } else {
          close(pipeFd);
        }
      }
      printf("armed\n");
      fflush(stdout);
      long timedOut = dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 5 * NSEC_PER_SEC));
      [session invalidate];
      if (timedOut != 0) return 1;
      printf("triggered\n");
      return 0;
    }
    if (geteuid() != 0 || argc != 1) return 1;
    NSMutableArray *checks = [NSMutableArray array];
    for (NSString *hash in authorizedHosts())
      [checks addObject:[NSString stringWithFormat:@"(%@)", YYRequirement(YYHost, hash)]];
    if (!checks.count) return 1;
    NSString *requirement = [checks componentsJoinedByString:@" or "];
    umask(0077);
    __attribute__((objc_precise_lifetime)) Listener *delegate = [Listener new];
    signal(SIGTERM, SIG_IGN);
    dispatch_source_t termSource = dispatch_source_create(
        DISPATCH_SOURCE_TYPE_SIGNAL, SIGTERM, 0,
        dispatch_get_global_queue(DISPATCH_QUEUE_PRIORITY_HIGH, 0));
    dispatch_source_set_event_handler(termSource, ^{
      [delegate shutdownActiveSessionSync];
      _exit(0);
    });
    dispatch_resume(termSource);
    NSXPCListener *listener =
        [[NSXPCListener alloc] initWithMachServiceName:[YYService stringByAppendingString:@".v3"]];
    delegate.hostRequirement = requirement;
    [listener setConnectionCodeSigningRequirement:requirement];
    listener.delegate = delegate;
    [listener resume];
    [[NSRunLoop currentRunLoop] run];
    (void)termSource;
    (void)delegate;
  }
  return 0;
}
