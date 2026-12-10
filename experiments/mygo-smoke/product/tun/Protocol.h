#import <Foundation/Foundation.h>
#import <Security/Security.h>

#define YYService @"studio.youyu.mac.tunnel"
@protocol YYTunnel
- (void)start:(int)port reply:(void (^)(NSString *message))reply;
- (void)status:(void (^)(NSString *message))reply;
- (void)stop:(void (^)(NSString *message))reply;
@end

// Both ends pin the peer to the matching Apple team and exact code identifier.
static NSString *YYRequirement(NSString *identifier) {
  SecCodeRef code = NULL;
  CFDictionaryRef details = NULL;
  if (SecCodeCopySelf(kSecCSDefaultFlags, &code) != errSecSuccess)
    return nil;
  OSStatus status =
      SecCodeCopySigningInformation(code, kSecCSSigningInformation, &details);
  CFRelease(code);
  if (status != errSecSuccess || !details)
    return nil;
  NSDictionary *info = CFBridgingRelease(details);
  NSString *team = info[(__bridge NSString *)kSecCodeInfoTeamIdentifier];
  if (team.length != 10 ||
      [team rangeOfCharacterFromSet:[[NSCharacterSet alphanumericCharacterSet]
                                        invertedSet]]
              .location != NSNotFound)
    return nil;
  return
      [NSString stringWithFormat:@"anchor apple generic and identifier \"%@\" "
                                 @"and certificate leaf[subject.OU] = \"%@\"",
                                 identifier, team];
}
