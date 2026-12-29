#import <Foundation/Foundation.h>
#import <Security/Security.h>

#define YYService @"studio.youyu.mac.tunnel"
#define YYHost @"studio.youyu.mac"
@protocol YYTunnel
- (void)approveSuccessor:(NSString *)hash reply:(void (^)(NSString *message))reply;
- (void)probe:(void (^)(NSString *message))reply;
- (void)start:(int)mixedPort
      dnsPort:(int)dnsPort
     childPid:(int)childPid
 livenessPipe:(NSFileHandle *)livenessPipe
        reply:(void (^)(NSString *message))reply;
- (void)status:(void (^)(NSString *message))reply;
- (void)stop:(void (^)(NSString *message))reply;
@end

// Ad-hoc signatures have no team. An identifier alone would trust any local
// program. Bind each end of the connection to this build's code directory.
static NSString *YYRequirement(NSString *identifier, NSString *hash) {
  if (hash.length != 40 ||
      [hash rangeOfCharacterFromSet:[[NSCharacterSet characterSetWithCharactersInString:
          @"0123456789abcdef"] invertedSet]].location != NSNotFound)
    return nil;
  return [NSString stringWithFormat:@"identifier \"%@\" and cdhash H\"%@\"", identifier, hash];
}

static NSString *YYHostIdentity(SecCodeRef code) {
  CFDictionaryRef details = NULL;
  if (SecCodeCopySigningInformation(code, kSecCSSigningInformation, &details) != errSecSuccess || !details)
    return nil;
  NSDictionary *info = CFBridgingRelease(details);
  NSData *unique = info[(__bridge NSString *)kSecCodeInfoUnique];
  if (unique.length != 20 || ![info[(__bridge NSString *)kSecCodeInfoIdentifier] isEqual:YYHost]) return nil;
  NSMutableString *hash = [NSMutableString string];
  const uint8_t *bytes = unique.bytes;
  for (NSUInteger i = 0; i < unique.length; i++) [hash appendFormat:@"%02x", bytes[i]];
  return hash;
}

// After a rollback the authenticated updater may be the first of two entries.
static inline NSString *YYUpdatedHosts(pid_t peer, NSArray<NSString *> *hosts, NSString *hash) {
  if (peer <= 0 || ![hash isKindOfClass:NSString.class] || !YYRequirement(YYHost, hash)) return nil;
  NSDictionary *attributes = @{(__bridge NSString *)kSecGuestAttributePid: @(peer)};
  SecCodeRef code = NULL;
  if (SecCodeCopyGuestWithAttributes(NULL, (__bridge CFDictionaryRef)attributes, kSecCSDefaultFlags, &code)
      != errSecSuccess) return nil;
  NSString *current = YYHostIdentity(code);
  CFRelease(code);
  if (!current || ![hosts containsObject:current]) return nil;
  return [NSString stringWithFormat:@"%@\n%@\n", current, hash];
}
