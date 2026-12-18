#import "Protocol.h"
#import <CommonCrypto/CommonDigest.h>
#import <SystemConfiguration/SystemConfiguration.h>
#import <errno.h>
#import <fcntl.h>
#import <ifaddrs.h>
#import <limits.h>
#import <libproc.h>
#import <mach-o/dyld.h>
#import <net/if.h>
#import <signal.h>
#import <spawn.h>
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

// Only the unprivileged engine handles subscriptions. The privileged relay
// has one fixed route to that engine and no API for loading files or URLs.
static NSString *configForPort(int port, NSString *device) {
  return [NSString
      stringWithFormat:
          @"mode: rule\nipv6: true\nallow-lan: false\nlog-level: warning\n"
           "external-controller-unix: control.sock\ntun:\n  device: %@\n  "
           "enable: true\n  stack: system\n  auto-route: true\n  "
           "auto-detect-interface: true\n  strict-route: true\n"
           "proxies:\n  - { name: Local, type: socks5, server: 127.0.0.1, "
           "port: %d, udp: true }\nrules:\n  - MATCH,Local\n",
          device, port];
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
        ok = [cfg isKindOfClass:NSDictionary.class] &&
             [cfg[@"tun"][@"enable"] boolValue];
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
@interface Session : NSObject <YYTunnel>
@property(nonatomic) pid_t child;
@property(nonatomic) pid_t peer;
@property(nonatomic, copy) NSString *device;
@property(nonatomic, copy) NSString *directory;
@property(nonatomic, strong) dispatch_queue_t queue;
@property(nonatomic) BOOL closed;
- (void)invalidate;
@end
@implementation Session
- (instancetype)init {
  if ((self = [super init]))
    _queue = dispatch_queue_create("studio.youyu.tunnel.session",
                                   DISPATCH_QUEUE_SERIAL);
  return self;
}
- (void)cleanup {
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
  if (self.directory) {
    [[NSFileManager defaultManager] removeItemAtPath:self.directory error:nil];
    self.directory = nil;
  }
}
- (void)start:(int)port reply:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    if (self.closed || self.child > 0 || port < 1024 || port > 65535) {
      reply(@"TUN 会话或端口无效");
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
      reply(@"没有可用的系统隧道接口");
      return;
    }
    self.device = device;
    char path[] = "/private/var/run/youyu-tun.XXXXXX";
    if (!mkdtemp(path)) {
      reply(@"无法创建 TUN 工作目录");
      return;
    }
    self.directory = [NSString stringWithUTF8String:path];
    NSString *exe = [self.directory stringByAppendingPathComponent:@"mihomo"];
    NSString *cfg =
        [self.directory stringByAppendingPathComponent:@"config.yaml"];
    NSString *coreError = nil;
    if (self.peer <= 0 || !stageAndVerifyCore(exe, self.peer, &coreError) ||
        ![configForPort(port, device) writeToFile:cfg
                                       atomically:YES
                                         encoding:NSUTF8StringEncoding
                                            error:nil]) {
      [self cleanup];
      reply(coreError ?: @"无法准备 TUN 内核");
      return;
    }
    posix_spawn_file_actions_t actions;
    posix_spawn_file_actions_init(&actions);
    posix_spawn_file_actions_addchdir_np(&actions, path);
    posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0);
    posix_spawn_file_actions_addopen(&actions, 1, "/dev/null", O_WRONLY, 0);
    posix_spawn_file_actions_adddup2(&actions, 1, 2);
    posix_spawnattr_t attr;
    posix_spawnattr_init(&attr);
    posix_spawnattr_setflags(&attr, POSIX_SPAWN_CLOEXEC_DEFAULT);
    char *env[] = {"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "GOMEMLIMIT=48MiB",
                   "GOGC=50", NULL};
    char *args[] = {(char *)exe.fileSystemRepresentation, "-d", path, "-f",
                    (char *)cfg.fileSystemRepresentation, NULL};
    pid_t pid = 0;
    int result = posix_spawn(&pid, args[0], &actions, &attr, args, env);
    posix_spawnattr_destroy(&attr);
    posix_spawn_file_actions_destroy(&actions);
    if (result == 0) {
      self.child = pid;
      for (int i = 0; i < 80; i++) {
        int status = 0;
        if (waitpid(pid, &status, WNOHANG) != 0) {
          self.child = 0;
          break;
        }
        if (interfaceReady(device) && controllerReady(self.directory)) {
          reply(@"");
          return;
        }
        usleep(100000);
      }
    }
    [self cleanup];
    reply(@"未能建立系统隧道，已撤销本次连接");
  });
}
- (void)status:(void (^)(NSString *))reply {
  dispatch_async(self.queue, ^{
    int status = 0;
    if (self.child > 0 && waitpid(self.child, &status, WNOHANG) == 0 &&
        interfaceReady(self.device)) {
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
    });
  }
}
- (BOOL)listener:(NSXPCListener *)listener
    shouldAcceptNewConnection:(NSXPCConnection *)peer {
  NSString *requirement = self.hostRequirement;
  uid_t console = (uid_t)-1;
  CFStringRef name = SCDynamicStoreCopyConsoleUser(NULL, &console, NULL);
  if (name)
    CFRelease(name);
  if (!requirement || console == 0 || console == (uid_t)-1 || peer.effectiveUserIdentifier != console || peer.processIdentifier <= 0)
    return NO;
  Session *session = [Session new];
  session.peer = peer.processIdentifier;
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
  peer.invalidationHandler = ^{
    [session invalidate];
    dispatch_async(session.queue, ^{
      @synchronized(self) {
        if (self.owner == weakPeer) {
          self.owner = nil;
          self.activeSession = nil;
        }
      }
    });
  };
  [peer resume];
  return YES;
}
@end
int main(int argc, const char *argv[]) {
  @autoreleasepool {
    if (argc == 2 && strcmp(argv[1], "--check-config") == 0) {
      printf("%s", configForPort(12345, @"utun30").UTF8String);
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
    if (geteuid() != 0 || argc != 2) return 1;
    NSString *hash = [NSString stringWithUTF8String:argv[1]];
    NSString *requirement = YYRequirement(YYHost, hash);
    if (!requirement) return 1;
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
        [[NSXPCListener alloc] initWithMachServiceName:[YYService stringByAppendingFormat:@".v2.%@", hash]];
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
