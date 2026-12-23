// Finder entry point. Keep startup, config and browser selection in the CLI.
#import <AppKit/AppKit.h>

static NSString *const FlyPath = @"/usr/local/bin/fly";

static NSString *runFly(NSString *argument) {
    NSTask *task = [[NSTask alloc] init];
    task.executableURL = [NSURL fileURLWithPath:FlyPath];
    task.arguments = @[argument];
    task.standardInput = NSFileHandle.fileHandleWithNullDevice;
    NSPipe *output = [NSPipe pipe];
    task.standardOutput = output;
    task.standardError = output;
    if (![task launchAndReturnError:nil]) {
        return @"无法运行 /usr/local/bin/fly。请重新安装 Fly 后再试。";
    }

    // Drain while the child runs. Never echo diagnostics or subscription data.
    NSData *data = [output.fileHandleForReading readDataToEndOfFile];
    [task waitUntilExit];
    NSString *text = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] ?: @"";
    if (task.terminationStatus != 0) {
        if ([text containsString:@"已被占用"]) {
            return @"管理端口被其他程序占用。请退出占用该端口的程序，再打开 Fly。";
        }
        return @"请在访达按 ⇧⌘G 前往 ~/.fly，查看 fly.log 了解原因。";
    }
    // "fly ui" also reports an unavailable browser on stdout with status 0.
    if ([argument isEqualToString:@"ui"] && [text containsString:@"无法自动打开"]) {
        return @"Fly 已启动。请在系统设置中指定默认浏览器，然后重新打开 Fly。";
    }
    return nil;
}

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        // Starting an existing subscription can take a few seconds.
        dispatch_async(dispatch_get_global_queue(QOS_CLASS_USER_INITIATED, 0), ^{
            NSString *message = runFly(@"start") ?: runFly(@"ui");
            dispatch_async(dispatch_get_main_queue(), ^{
                if (message) {
                    [NSApp activateIgnoringOtherApps:YES];
                    NSAlert *alert = [[NSAlert alloc] init];
                    alert.messageText = @"无法打开 Fly 管理页";
                    alert.informativeText = message;
                    [alert addButtonWithTitle:@"知道了"];
                    [alert runModal];
                }
                [NSApp terminate:nil];
            });
        });
        [NSApp run];
    }
    return 0;
}
