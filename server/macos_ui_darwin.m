#import <Cocoa/Cocoa.h>
#import <Carbon/Carbon.h>
#import "macos_ui_darwin.h"

static NSString *const kSHDistributedShowWindowNotification = @"app.snaphaven.server.showWindow";

static void sh_ui_activate_app(void) {
    if (@available(macOS 14.0, *)) {
        [NSApp activate];
    } else {
        [[NSRunningApplication currentApplication] activateWithOptions:NSApplicationActivateAllWindows];
    }
}

static NSTextField *sh_make_label(NSString *text, CGFloat fontSize, NSFontWeight weight, NSColor *color) {
    NSTextField *label = [NSTextField labelWithString:text ?: @""];
    label.translatesAutoresizingMaskIntoConstraints = NO;
    label.font = [NSFont systemFontOfSize:fontSize weight:weight];
    label.textColor = color ?: [NSColor labelColor];
    label.lineBreakMode = NSLineBreakByTruncatingTail;
    return label;
}

static NSTextField *sh_make_wrapping_label(NSString *text, CGFloat fontSize, NSColor *color) {
    NSTextField *label = [NSTextField wrappingLabelWithString:text ?: @""];
    label.translatesAutoresizingMaskIntoConstraints = NO;
    label.font = [NSFont systemFontOfSize:fontSize weight:NSFontWeightRegular];
    label.textColor = color ?: [NSColor secondaryLabelColor];
    label.selectable = YES;
    return label;
}

static NSTextField *sh_make_mono_value(NSString *text) {
    NSTextField *label = [NSTextField labelWithString:text ?: @""];
    label.translatesAutoresizingMaskIntoConstraints = NO;
    label.font = [NSFont monospacedSystemFontOfSize:12 weight:NSFontWeightRegular];
    label.textColor = [NSColor labelColor];
    label.selectable = YES;
    label.lineBreakMode = NSLineBreakByTruncatingMiddle;
    return label;
}

static NSBox *sh_make_card(void) {
    NSBox *box = [[NSBox alloc] initWithFrame:NSZeroRect];
    box.translatesAutoresizingMaskIntoConstraints = NO;
    box.boxType = NSBoxCustom;
    box.cornerRadius = 10.0;
    box.borderWidth = 1.0;
    box.borderColor = [[NSColor separatorColor] colorWithAlphaComponent:0.5];
    box.fillColor = [NSColor controlBackgroundColor];
    box.titlePosition = NSNoTitle;
    return box;
}

static NSButton *sh_make_button(NSString *title, NSString *symbolName, id target, SEL action) {
    NSButton *btn = [NSButton buttonWithTitle:title target:target action:action];
    btn.translatesAutoresizingMaskIntoConstraints = NO;
    btn.bezelStyle = NSBezelStyleRounded;
    if (symbolName != nil) {
        NSImage *img = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:title];
        if (img != nil) {
            btn.image = img;
            btn.imagePosition = NSImageLeading;
        }
    }
    return btn;
}

@interface SHSidebarButton : NSButton
@property (nonatomic, assign) BOOL shSelected;
@end

@implementation SHSidebarButton
- (void)setShSelected:(BOOL)shSelected {
    _shSelected = shSelected;
    self.wantsLayer = YES;
    self.layer.cornerRadius = 6.0;
    if (shSelected) {
        self.layer.backgroundColor = [[NSColor controlAccentColor] colorWithAlphaComponent:0.18].CGColor;
        self.contentTintColor = [NSColor controlAccentColor];
    } else {
        self.layer.backgroundColor = [NSColor clearColor].CGColor;
        self.contentTintColor = [NSColor labelColor];
    }
}
@end

@interface SHMainWindowController : NSObject <NSWindowDelegate, NSTableViewDataSource, NSTableViewDelegate>

@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) NSArray<SHSidebarButton *> *sidebarButtons;
@property (nonatomic, strong) NSArray<NSView *> *tabViews;
@property (nonatomic, assign) NSInteger activeTab;

// Sidebar status widgets
@property (nonatomic, strong) NSTextField *sidebarVersionLabel;
@property (nonatomic, strong) NSView *sidebarStatusDot;
@property (nonatomic, strong) NSTextField *sidebarStatusLabel;
@property (nonatomic, strong) NSButton *sidebarToggleBtn;

// Tab 0: Pairing
@property (nonatomic, strong) NSImageView *qrImageView;
@property (nonatomic, strong) NSTextField *pairingTargetValue;
@property (nonatomic, strong) NSTextField *pairingFPValue;
@property (nonatomic, strong) NSTextField *pairingURLValue;

// Tab 1: Devices
@property (nonatomic, strong) NSTableView *devicesTable;
@property (nonatomic, strong) NSTextField *devicesEmptyLabel;
@property (nonatomic, strong) NSButton *renameDeviceBtn;
@property (nonatomic, strong) NSButton *revokeDeviceBtn;
@property (nonatomic, strong) NSButton *deleteDeviceBtn;
@property (nonatomic, strong) NSArray<NSDictionary *> *devicesData;

// Tab 2: Status
@property (nonatomic, strong) NSView *statusBigDot;
@property (nonatomic, strong) NSTextField *statusStateValue;
@property (nonatomic, strong) NSTextField *statusPortValue;
@property (nonatomic, strong) NSTextField *statusURLValue;
@property (nonatomic, strong) NSTextField *statusSyncDirValue;
@property (nonatomic, strong) NSTextField *statusDevicesValue;
@property (nonatomic, strong) NSTextField *statusVersionValue;
@property (nonatomic, strong) NSTextField *statusUpdateValue;
@property (nonatomic, strong) NSButton *statusToggleBtn;

// Tab 3: Settings
@property (nonatomic, strong) NSTextField *settingsSyncDirField;
@property (nonatomic, strong) NSPopUpButton *settingsFolderOrgPopup;
@property (nonatomic, strong) NSTextField *settingsPortField;
@property (nonatomic, strong) NSButton *settingsAutoStartCheckbox;
@property (nonatomic, strong) NSTextField *settingsFeedbackLabel;
@property (nonatomic, assign) BOOL settingsLoadedOnce;

// Tab 4: Logs
@property (nonatomic, strong) NSTextView *logsTextView;

// Cached state
@property (nonatomic, copy) NSString *currentGRPCTarget;
@property (nonatomic, copy) NSString *currentFingerprint;
@property (nonatomic, copy) NSString *currentServerURL;
@property (nonatomic, assign) BOOL currentRunning;

- (void)setupAndShow;
- (void)showWindowAndSelectTab:(NSInteger)tabIndex;
- (void)applyStateDict:(NSDictionary *)state qrImage:(NSImage *)qrImage;
- (void)setLogsText:(NSString *)text;
- (void)appendLogLine:(NSString *)line;
- (void)showSettingsFeedback:(NSString *)msg isError:(BOOL)isError;

@end

static SHMainWindowController *gSHController = nil;

@implementation SHMainWindowController

- (void)setupAndShow {
    if (self.window != nil) {
        [self showWindowAndSelectTab:self.activeTab];
        return;
    }

    [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
    [self setupMainMenu];
    [self registerReopenHandlers];

    NSRect frame = NSMakeRect(0, 0, 880, 610);
    NSWindowStyleMask style = NSWindowStyleMaskTitled |
                              NSWindowStyleMaskClosable |
                              NSWindowStyleMaskMiniaturizable |
                              NSWindowStyleMaskResizable;

    self.window = [[NSWindow alloc] initWithContentRect:frame
                                              styleMask:style
                                                backing:NSBackingStoreBuffered
                                                  defer:NO];
    self.window.title = @"SnapHaven Server";
    self.window.minSize = NSMakeSize(740, 500);
    self.window.releasedWhenClosed = NO;
    self.window.delegate = self;
    [self.window center];

    NSView *root = [[NSView alloc] initWithFrame:frame];
    root.translatesAutoresizingMaskIntoConstraints = YES;
    self.window.contentView = root;

    // Sidebar (vibrant macOS sidebar material)
    NSVisualEffectView *sidebar = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    sidebar.translatesAutoresizingMaskIntoConstraints = NO;
    sidebar.material = NSVisualEffectMaterialSidebar;
    sidebar.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    sidebar.state = NSVisualEffectStateFollowsWindowActiveState;
    [root addSubview:sidebar];

    // Vertical divider
    NSBox *divider = [[NSBox alloc] initWithFrame:NSZeroRect];
    divider.translatesAutoresizingMaskIntoConstraints = NO;
    divider.boxType = NSBoxSeparator;
    [root addSubview:divider];

    // Content container
    NSView *contentHost = [[NSView alloc] initWithFrame:NSZeroRect];
    contentHost.translatesAutoresizingMaskIntoConstraints = NO;
    [root addSubview:contentHost];

    [NSLayoutConstraint activateConstraints:@[
        [sidebar.leadingAnchor constraintEqualToAnchor:root.leadingAnchor],
        [sidebar.topAnchor constraintEqualToAnchor:root.topAnchor],
        [sidebar.bottomAnchor constraintEqualToAnchor:root.bottomAnchor],
        [sidebar.widthAnchor constraintEqualToConstant:220],

        [divider.leadingAnchor constraintEqualToAnchor:sidebar.trailingAnchor],
        [divider.topAnchor constraintEqualToAnchor:root.topAnchor],
        [divider.bottomAnchor constraintEqualToAnchor:root.bottomAnchor],
        [divider.widthAnchor constraintEqualToConstant:1],

        [contentHost.leadingAnchor constraintEqualToAnchor:divider.trailingAnchor],
        [contentHost.trailingAnchor constraintEqualToAnchor:root.trailingAnchor],
        [contentHost.topAnchor constraintEqualToAnchor:root.topAnchor],
        [contentHost.bottomAnchor constraintEqualToAnchor:root.bottomAnchor],
    ]];

    [self buildSidebarInView:sidebar];

    NSView *tab0 = [self buildPairingTab];
    NSView *tab1 = [self buildDevicesTab];
    NSView *tab2 = [self buildStatusTab];
    NSView *tab3 = [self buildSettingsTab];
    NSView *tab4 = [self buildLogsTab];
    self.tabViews = @[tab0, tab1, tab2, tab3, tab4];

    for (NSView *v in self.tabViews) {
        v.translatesAutoresizingMaskIntoConstraints = NO;
        v.hidden = YES;
        [contentHost addSubview:v];
        [NSLayoutConstraint activateConstraints:@[
            [v.leadingAnchor constraintEqualToAnchor:contentHost.leadingAnchor],
            [v.trailingAnchor constraintEqualToAnchor:contentHost.trailingAnchor],
            [v.topAnchor constraintEqualToAnchor:contentHost.topAnchor],
            [v.bottomAnchor constraintEqualToAnchor:contentHost.bottomAnchor],
        ]];
    }

    [self selectTab:0];
    [self showWindowAndSelectTab:0];
}

- (void)setupMainMenu {
    NSMenu *mainMenu = [[NSMenu alloc] initWithTitle:@"MainMenu"];

    // App menu
    NSMenuItem *appItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:appItem];
    NSMenu *appMenu = [[NSMenu alloc] initWithTitle:@"SnapHaven Server"];
    [appMenu addItemWithTitle:@"About SnapHaven Server" action:@selector(onAboutClicked:) keyEquivalent:@""].target = self;
    [appMenu addItem:[NSMenuItem separatorItem]];
    [appMenu addItemWithTitle:@"Settings…" action:@selector(onOpenSettingsMenu:) keyEquivalent:@","].target = self;
    [appMenu addItem:[NSMenuItem separatorItem]];
    [appMenu addItemWithTitle:@"Hide SnapHaven Server" action:@selector(hide:) keyEquivalent:@"h"];
    NSMenuItem *hideOthers = [appMenu addItemWithTitle:@"Hide Others" action:@selector(hideOtherApplications:) keyEquivalent:@"h"];
    hideOthers.keyEquivalentModifierMask = NSEventModifierFlagOption | NSEventModifierFlagCommand;
    [appMenu addItemWithTitle:@"Show All" action:@selector(unhideAllApplications:) keyEquivalent:@""];
    [appMenu addItem:[NSMenuItem separatorItem]];
    [appMenu addItemWithTitle:@"Quit SnapHaven Server" action:@selector(onQuitClicked:) keyEquivalent:@"q"].target = self;
    appItem.submenu = appMenu;

    // Edit menu (enables Cmd+C, Cmd+V, Cmd+A in text fields and log view)
    NSMenuItem *editItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:editItem];
    NSMenu *editMenu = [[NSMenu alloc] initWithTitle:@"Edit"];
    [editMenu addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
    [editMenu addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
    [editMenu addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
    [editMenu addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
    editItem.submenu = editMenu;

    // Window menu
    NSMenuItem *winItem = [[NSMenuItem alloc] init];
    [mainMenu addItem:winItem];
    NSMenu *winMenu = [[NSMenu alloc] initWithTitle:@"Window"];
    [winMenu addItemWithTitle:@"Close Window" action:@selector(performClose:) keyEquivalent:@"w"];
    [winMenu addItemWithTitle:@"Minimize" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
    winItem.submenu = winMenu;

    [NSApp setMainMenu:mainMenu];
}

- (void)registerReopenHandlers {
    [[NSAppleEventManager sharedAppleEventManager]
        setEventHandler:self
            andSelector:@selector(handleReopenEvent:withReplyEvent:)
          forEventClass:kCoreEventClass
             andEventID:kAEReopenApplication];

    [[NSDistributedNotificationCenter defaultCenter]
        addObserver:self
           selector:@selector(handleDistributedShowWindow:)
               name:kSHDistributedShowWindowNotification
             object:nil];
}

- (void)handleReopenEvent:(NSAppleEventDescriptor *)event withReplyEvent:(NSAppleEventDescriptor *)replyEvent {
    (void)event;
    (void)replyEvent;
    [self showWindowAndSelectTab:self.activeTab];
}

- (void)handleDistributedShowWindow:(NSNotification *)note {
    (void)note;
    dispatch_async(dispatch_get_main_queue(), ^{
        [self showWindowAndSelectTab:self.activeTab];
    });
}

- (BOOL)windowShouldClose:(NSWindow *)sender {
    [sender orderOut:nil];
    return NO;
}

- (void)showWindowAndSelectTab:(NSInteger)tabIndex {
    if (self.window == nil) {
        [self setupAndShow];
    }
    if (tabIndex >= 0 && tabIndex < (NSInteger)self.tabViews.count) {
        [self selectTab:tabIndex];
    }
    sh_ui_activate_app();
    [self.window makeKeyAndOrderFront:nil];
    go_sh_request_refresh();
}

#pragma mark - Sidebar

- (void)buildSidebarInView:(NSView *)sidebar {
    // App header
    NSImageView *iconView = [[NSImageView alloc] initWithFrame:NSZeroRect];
    iconView.translatesAutoresizingMaskIntoConstraints = NO;
    iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    NSImage *appIcon = [NSApp applicationIconImage];
    if (appIcon == nil) {
        appIcon = [NSImage imageWithSystemSymbolName:@"photo.on.rectangle.angled" accessibilityDescription:@"SnapHaven"];
    }
    iconView.image = appIcon;
    [sidebar addSubview:iconView];

    NSTextField *appTitle = sh_make_label(@"SnapHaven", 15, NSFontWeightSemibold, [NSColor labelColor]);
    self.sidebarVersionLabel = sh_make_label(@"Server", 11, NSFontWeightRegular, [NSColor secondaryLabelColor]);
    [sidebar addSubview:appTitle];
    [sidebar addSubview:self.sidebarVersionLabel];

    // Status pill
    NSBox *statusPill = [[NSBox alloc] initWithFrame:NSZeroRect];
    statusPill.translatesAutoresizingMaskIntoConstraints = NO;
    statusPill.boxType = NSBoxCustom;
    statusPill.cornerRadius = 7.0;
    statusPill.borderWidth = 0;
    statusPill.fillColor = [[NSColor controlBackgroundColor] colorWithAlphaComponent:0.7];
    statusPill.titlePosition = NSNoTitle;
    [sidebar addSubview:statusPill];

    self.sidebarStatusDot = [[NSView alloc] initWithFrame:NSZeroRect];
    self.sidebarStatusDot.translatesAutoresizingMaskIntoConstraints = NO;
    self.sidebarStatusDot.wantsLayer = YES;
    self.sidebarStatusDot.layer.cornerRadius = 4.5;
    self.sidebarStatusDot.layer.backgroundColor = [NSColor systemGreenColor].CGColor;
    [statusPill addSubview:self.sidebarStatusDot];

    self.sidebarStatusLabel = sh_make_label(@"Server Running", 12, NSFontWeightMedium, [NSColor labelColor]);
    [statusPill addSubview:self.sidebarStatusLabel];

    [NSLayoutConstraint activateConstraints:@[
        [self.sidebarStatusDot.leadingAnchor constraintEqualToAnchor:statusPill.leadingAnchor constant:10],
        [self.sidebarStatusDot.centerYAnchor constraintEqualToAnchor:statusPill.centerYAnchor],
        [self.sidebarStatusDot.widthAnchor constraintEqualToConstant:9],
        [self.sidebarStatusDot.heightAnchor constraintEqualToConstant:9],

        [self.sidebarStatusLabel.leadingAnchor constraintEqualToAnchor:self.sidebarStatusDot.trailingAnchor constant:8],
        [self.sidebarStatusLabel.trailingAnchor constraintEqualToAnchor:statusPill.trailingAnchor constant:-8],
        [self.sidebarStatusLabel.centerYAnchor constraintEqualToAnchor:statusPill.centerYAnchor],
    ]];

    // Navigation items
    NSArray<NSArray<NSString *> *> *items = @[
        @[@"Pairing QR Code", @"qrcode"],
        @[@"Paired Devices",  @"iphone.gen3"],
        @[@"Server Status",   @"server.rack"],
        @[@"Settings",        @"gearshape"],
        @[@"Live Logs",       @"doc.text.magnifyingglass"],
    ];

    NSMutableArray<SHSidebarButton *> *btns = [NSMutableArray array];
    NSView *prevAnchorView = statusPill;

    for (NSUInteger i = 0; i < items.count; i++) {
        SHSidebarButton *btn = [[SHSidebarButton alloc] initWithFrame:NSZeroRect];
        btn.translatesAutoresizingMaskIntoConstraints = NO;
        btn.title = [NSString stringWithFormat:@" %@", items[i][0]];
        btn.bordered = NO;
        btn.alignment = NSTextAlignmentLeft;
        btn.font = [NSFont systemFontOfSize:13 weight:NSFontWeightMedium];
        btn.tag = (NSInteger)i;
        btn.target = self;
        btn.action = @selector(onSidebarButtonClicked:);
        NSImage *sym = [NSImage imageWithSystemSymbolName:items[i][1] accessibilityDescription:items[i][0]];
        if (sym != nil) {
            btn.image = sym;
            btn.imagePosition = NSImageLeading;
        }
        [sidebar addSubview:btn];
        [btns addObject:btn];

        CGFloat topGap = (i == 0) ? 16 : 4;
        [NSLayoutConstraint activateConstraints:@[
            [btn.leadingAnchor constraintEqualToAnchor:sidebar.leadingAnchor constant:12],
            [btn.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
            [btn.topAnchor constraintEqualToAnchor:prevAnchorView.bottomAnchor constant:topGap],
            [btn.heightAnchor constraintEqualToConstant:32],
        ]];
        prevAnchorView = btn;
    }
    self.sidebarButtons = btns;

    // Bottom quick actions
    NSButton *photosBtn = sh_make_button(@"Open Photos Folder", @"folder", self, @selector(onOpenPhotosClicked:));
    self.sidebarToggleBtn = sh_make_button(@"Pause Server", @"pause.circle", self, @selector(onToggleServerClicked:));
    [sidebar addSubview:photosBtn];
    [sidebar addSubview:self.sidebarToggleBtn];

    [NSLayoutConstraint activateConstraints:@[
        [iconView.leadingAnchor constraintEqualToAnchor:sidebar.leadingAnchor constant:16],
        [iconView.topAnchor constraintEqualToAnchor:sidebar.topAnchor constant:18],
        [iconView.widthAnchor constraintEqualToConstant:36],
        [iconView.heightAnchor constraintEqualToConstant:36],

        [appTitle.leadingAnchor constraintEqualToAnchor:iconView.trailingAnchor constant:10],
        [appTitle.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
        [appTitle.topAnchor constraintEqualToAnchor:iconView.topAnchor constant:1],

        [self.sidebarVersionLabel.leadingAnchor constraintEqualToAnchor:appTitle.leadingAnchor],
        [self.sidebarVersionLabel.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
        [self.sidebarVersionLabel.topAnchor constraintEqualToAnchor:appTitle.bottomAnchor constant:2],

        [statusPill.leadingAnchor constraintEqualToAnchor:sidebar.leadingAnchor constant:12],
        [statusPill.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
        [statusPill.topAnchor constraintEqualToAnchor:iconView.bottomAnchor constant:14],
        [statusPill.heightAnchor constraintEqualToConstant:30],

        [self.sidebarToggleBtn.leadingAnchor constraintEqualToAnchor:sidebar.leadingAnchor constant:12],
        [self.sidebarToggleBtn.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
        [self.sidebarToggleBtn.bottomAnchor constraintEqualToAnchor:sidebar.bottomAnchor constant:-14],

        [photosBtn.leadingAnchor constraintEqualToAnchor:sidebar.leadingAnchor constant:12],
        [photosBtn.trailingAnchor constraintEqualToAnchor:sidebar.trailingAnchor constant:-12],
        [photosBtn.bottomAnchor constraintEqualToAnchor:self.sidebarToggleBtn.topAnchor constant:-8],
    ]];
}

- (void)selectTab:(NSInteger)index {
    if (index < 0 || index >= (NSInteger)self.tabViews.count) {
        return;
    }
    self.activeTab = index;
    for (NSInteger i = 0; i < (NSInteger)self.tabViews.count; i++) {
        self.tabViews[i].hidden = (i != index);
        self.sidebarButtons[i].shSelected = (i == index);
    }
    if (index == 1) {
        go_sh_request_refresh();
    }
}

- (void)onSidebarButtonClicked:(NSButton *)sender {
    [self selectTab:sender.tag];
}

#pragma mark - Tab 0: Pairing QR Code

- (NSView *)buildPairingTab {
    NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];

    NSTextField *title = sh_make_label(@"Pair Mobile Device", 20, NSFontWeightBold, [NSColor labelColor]);
    NSTextField *subtitle = sh_make_wrapping_label(
        @"Scan this QR code with the SnapHaven mobile app to securely pair your device over local Wi-Fi using mutual TLS (mTLS).",
        13, [NSColor secondaryLabelColor]);
    NSButton *refreshBtn = sh_make_button(@"Refresh Network", @"arrow.clockwise", self, @selector(onRefreshNetworkClicked:));

    [container addSubview:title];
    [container addSubview:subtitle];
    [container addSubview:refreshBtn];

    // White QR card so the QR code always has high contrast in Dark & Light Mode
    NSBox *qrCard = [[NSBox alloc] initWithFrame:NSZeroRect];
    qrCard.translatesAutoresizingMaskIntoConstraints = NO;
    qrCard.boxType = NSBoxCustom;
    qrCard.cornerRadius = 14.0;
    qrCard.borderWidth = 1.0;
    qrCard.borderColor = [[NSColor separatorColor] colorWithAlphaComponent:0.4];
    qrCard.fillColor = [NSColor whiteColor];
    qrCard.titlePosition = NSNoTitle;
    [container addSubview:qrCard];

    self.qrImageView = [[NSImageView alloc] initWithFrame:NSZeroRect];
    self.qrImageView.translatesAutoresizingMaskIntoConstraints = NO;
    self.qrImageView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [qrCard addSubview:self.qrImageView];

    [NSLayoutConstraint activateConstraints:@[
        [self.qrImageView.leadingAnchor constraintEqualToAnchor:qrCard.leadingAnchor constant:14],
        [self.qrImageView.trailingAnchor constraintEqualToAnchor:qrCard.trailingAnchor constant:-14],
        [self.qrImageView.topAnchor constraintEqualToAnchor:qrCard.topAnchor constant:14],
        [self.qrImageView.bottomAnchor constraintEqualToAnchor:qrCard.bottomAnchor constant:-14],
    ]];

    // Connection details card
    NSBox *infoCard = sh_make_card();
    [container addSubview:infoCard];

    NSTextField *targetLbl = sh_make_label(@"gRPC Target", 11, NSFontWeightSemibold, [NSColor secondaryLabelColor]);
    self.pairingTargetValue = sh_make_mono_value(@"—");
    NSButton *copyTargetBtn = sh_make_button(@"Copy", @"doc.on.doc", self, @selector(onCopyTargetClicked:));
    copyTargetBtn.controlSize = NSControlSizeSmall;

    NSTextField *fpLbl = sh_make_label(@"CA Fingerprint", 11, NSFontWeightSemibold, [NSColor secondaryLabelColor]);
    self.pairingFPValue = sh_make_mono_value(@"—");
    NSButton *copyFPBtn = sh_make_button(@"Copy", @"doc.on.doc", self, @selector(onCopyFPClicked:));
    copyFPBtn.controlSize = NSControlSizeSmall;

    NSTextField *urlLbl = sh_make_label(@"Local Server Address", 11, NSFontWeightSemibold, [NSColor secondaryLabelColor]);
    self.pairingURLValue = sh_make_mono_value(@"—");
    NSButton *copyURLBtn = sh_make_button(@"Copy", @"doc.on.doc", self, @selector(onCopyURLClicked:));
    copyURLBtn.controlSize = NSControlSizeSmall;

    [infoCard addSubview:targetLbl];
    [infoCard addSubview:self.pairingTargetValue];
    [infoCard addSubview:copyTargetBtn];
    [infoCard addSubview:fpLbl];
    [infoCard addSubview:self.pairingFPValue];
    [infoCard addSubview:copyFPBtn];
    [infoCard addSubview:urlLbl];
    [infoCard addSubview:self.pairingURLValue];
    [infoCard addSubview:copyURLBtn];

    [NSLayoutConstraint activateConstraints:@[
        [targetLbl.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [targetLbl.topAnchor constraintEqualToAnchor:infoCard.topAnchor constant:12],

        [copyTargetBtn.trailingAnchor constraintEqualToAnchor:infoCard.trailingAnchor constant:-12],
        [copyTargetBtn.centerYAnchor constraintEqualToAnchor:self.pairingTargetValue.centerYAnchor],

        [self.pairingTargetValue.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [self.pairingTargetValue.trailingAnchor constraintLessThanOrEqualToAnchor:copyTargetBtn.leadingAnchor constant:-10],
        [self.pairingTargetValue.topAnchor constraintEqualToAnchor:targetLbl.bottomAnchor constant:2],

        [fpLbl.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [fpLbl.topAnchor constraintEqualToAnchor:self.pairingTargetValue.bottomAnchor constant:10],

        [copyFPBtn.trailingAnchor constraintEqualToAnchor:infoCard.trailingAnchor constant:-12],
        [copyFPBtn.centerYAnchor constraintEqualToAnchor:self.pairingFPValue.centerYAnchor],

        [self.pairingFPValue.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [self.pairingFPValue.trailingAnchor constraintLessThanOrEqualToAnchor:copyFPBtn.leadingAnchor constant:-10],
        [self.pairingFPValue.topAnchor constraintEqualToAnchor:fpLbl.bottomAnchor constant:2],

        [urlLbl.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [urlLbl.topAnchor constraintEqualToAnchor:self.pairingFPValue.bottomAnchor constant:10],

        [copyURLBtn.trailingAnchor constraintEqualToAnchor:infoCard.trailingAnchor constant:-12],
        [copyURLBtn.centerYAnchor constraintEqualToAnchor:self.pairingURLValue.centerYAnchor],

        [self.pairingURLValue.leadingAnchor constraintEqualToAnchor:infoCard.leadingAnchor constant:14],
        [self.pairingURLValue.trailingAnchor constraintLessThanOrEqualToAnchor:copyURLBtn.leadingAnchor constant:-10],
        [self.pairingURLValue.topAnchor constraintEqualToAnchor:urlLbl.bottomAnchor constant:2],
        [self.pairingURLValue.bottomAnchor constraintEqualToAnchor:infoCard.bottomAnchor constant:-12],
    ]];

    // macOS tip note
    NSTextField *tipLabel = sh_make_wrapping_label(
        @"Tip: If your phone cannot connect, verify System Settings → Privacy & Security → Local Network is enabled for SnapHaven Server, and ensure your Mac and phone are on the same Wi-Fi network.",
        11.5, [NSColor secondaryLabelColor]);
    [container addSubview:tipLabel];

    [NSLayoutConstraint activateConstraints:@[
        [title.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [title.topAnchor constraintEqualToAnchor:container.topAnchor constant:22],

        [refreshBtn.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [refreshBtn.centerYAnchor constraintEqualToAnchor:title.centerYAnchor],

        [subtitle.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [subtitle.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [subtitle.topAnchor constraintEqualToAnchor:title.bottomAnchor constant:6],

        [qrCard.centerXAnchor constraintEqualToAnchor:container.centerXAnchor],
        [qrCard.topAnchor constraintEqualToAnchor:subtitle.bottomAnchor constant:18],
        [qrCard.widthAnchor constraintEqualToConstant:216],
        [qrCard.heightAnchor constraintEqualToConstant:216],

        [infoCard.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [infoCard.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [infoCard.topAnchor constraintEqualToAnchor:qrCard.bottomAnchor constant:18],

        [tipLabel.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [tipLabel.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [tipLabel.topAnchor constraintEqualToAnchor:infoCard.bottomAnchor constant:12],
    ]];

    return container;
}

#pragma mark - Tab 1: Paired Devices

- (NSView *)buildDevicesTab {
    NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];

    NSTextField *title = sh_make_label(@"Paired Devices", 20, NSFontWeightBold, [NSColor labelColor]);
    NSButton *refreshBtn = sh_make_button(@"Refresh", @"arrow.clockwise", self, @selector(onRefreshDevicesClicked:));
    [container addSubview:title];
    [container addSubview:refreshBtn];

    NSScrollView *scroll = [[NSScrollView alloc] initWithFrame:NSZeroRect];
    scroll.translatesAutoresizingMaskIntoConstraints = NO;
    scroll.hasVerticalScroller = YES;
    scroll.borderType = NSBezelBorder;

    self.devicesTable = [[NSTableView alloc] initWithFrame:NSZeroRect];
    self.devicesTable.usesAlternatingRowBackgroundColors = YES;
    self.devicesTable.rowHeight = 26.0;
    self.devicesTable.dataSource = self;
    self.devicesTable.delegate = self;

    NSArray<NSArray *> *cols = @[
        @[@"name", @"Name", @(150)],
        @[@"model", @"Model", @(130)],
        @[@"status", @"Status", @(76)],
        @[@"last_seen", @"Last Seen", @(125)],
        @[@"paired", @"Paired", @(125)],
    ];
    for (NSArray *c in cols) {
        NSTableColumn *col = [[NSTableColumn alloc] initWithIdentifier:c[0]];
        col.title = c[1];
        col.width = [c[2] doubleValue];
        col.minWidth = 60;
        [self.devicesTable addTableColumn:col];
    }

    scroll.documentView = self.devicesTable;
    [container addSubview:scroll];

    self.devicesEmptyLabel = sh_make_wrapping_label(
        @"No mobile devices have paired yet.\nOpen Pairing QR Code and scan with the SnapHaven mobile app.",
        13, [NSColor secondaryLabelColor]);
    self.devicesEmptyLabel.alignment = NSTextAlignmentCenter;
    [container addSubview:self.devicesEmptyLabel];

    self.renameDeviceBtn = sh_make_button(@"Rename…", @"pencil", self, @selector(onRenameDeviceClicked:));
    self.revokeDeviceBtn = sh_make_button(@"Revoke Access", @"hand.raised", self, @selector(onToggleRevokeDeviceClicked:));
    self.deleteDeviceBtn = sh_make_button(@"Remove", @"trash", self, @selector(onDeleteDeviceClicked:));
    self.renameDeviceBtn.enabled = NO;
    self.revokeDeviceBtn.enabled = NO;
    self.deleteDeviceBtn.enabled = NO;

    [container addSubview:self.renameDeviceBtn];
    [container addSubview:self.revokeDeviceBtn];
    [container addSubview:self.deleteDeviceBtn];

    [NSLayoutConstraint activateConstraints:@[
        [title.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [title.topAnchor constraintEqualToAnchor:container.topAnchor constant:22],

        [refreshBtn.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [refreshBtn.centerYAnchor constraintEqualToAnchor:title.centerYAnchor],

        [scroll.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [scroll.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [scroll.topAnchor constraintEqualToAnchor:title.bottomAnchor constant:16],
        [scroll.bottomAnchor constraintEqualToAnchor:self.renameDeviceBtn.topAnchor constant:-14],

        [self.devicesEmptyLabel.centerXAnchor constraintEqualToAnchor:scroll.centerXAnchor],
        [self.devicesEmptyLabel.centerYAnchor constraintEqualToAnchor:scroll.centerYAnchor],
        [self.devicesEmptyLabel.widthAnchor constraintLessThanOrEqualToAnchor:scroll.widthAnchor constant:-40],

        [self.renameDeviceBtn.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [self.renameDeviceBtn.bottomAnchor constraintEqualToAnchor:container.bottomAnchor constant:-20],

        [self.revokeDeviceBtn.leadingAnchor constraintEqualToAnchor:self.renameDeviceBtn.trailingAnchor constant:10],
        [self.revokeDeviceBtn.centerYAnchor constraintEqualToAnchor:self.renameDeviceBtn.centerYAnchor],

        [self.deleteDeviceBtn.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [self.deleteDeviceBtn.centerYAnchor constraintEqualToAnchor:self.renameDeviceBtn.centerYAnchor],
    ]];

    return container;
}

#pragma mark - Tab 2: Server Status

- (NSView *)buildStatusTab {
    NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];

    NSTextField *title = sh_make_label(@"Server Status", 20, NSFontWeightBold, [NSColor labelColor]);
    [container addSubview:title];

    NSBox *card = sh_make_card();
    [container addSubview:card];

    self.statusBigDot = [[NSView alloc] initWithFrame:NSZeroRect];
    self.statusBigDot.translatesAutoresizingMaskIntoConstraints = NO;
    self.statusBigDot.wantsLayer = YES;
    self.statusBigDot.layer.cornerRadius = 6.0;
    self.statusBigDot.layer.backgroundColor = [NSColor systemGreenColor].CGColor;
    [card addSubview:self.statusBigDot];

    self.statusStateValue = sh_make_label(@"Running (mTLS gRPC)", 15, NSFontWeightSemibold, [NSColor labelColor]);
    [card addSubview:self.statusStateValue];

    self.statusPortValue = sh_make_mono_value(@"—");
    self.statusURLValue = sh_make_mono_value(@"—");
    self.statusSyncDirValue = sh_make_mono_value(@"—");
    self.statusDevicesValue = sh_make_label(@"0 active", 13, NSFontWeightRegular, [NSColor labelColor]);
    self.statusVersionValue = sh_make_label(@"—", 13, NSFontWeightRegular, [NSColor labelColor]);
    self.statusUpdateValue = sh_make_label(@"—", 13, NSFontWeightRegular, [NSColor secondaryLabelColor]);

    NSArray<NSArray *> *rows = @[
        @[@"Bound Port", self.statusPortValue],
        @[@"Local Address", self.statusURLValue],
        @[@"Sync Directory", self.statusSyncDirValue],
        @[@"Paired Devices", self.statusDevicesValue],
        @[@"Server Version", self.statusVersionValue],
        @[@"Updates", self.statusUpdateValue],
    ];

    NSView *prev = self.statusStateValue;
    for (NSUInteger i = 0; i < rows.count; i++) {
        NSTextField *kLbl = sh_make_label(rows[i][0], 12, NSFontWeightMedium, [NSColor secondaryLabelColor]);
        NSView *valView = rows[i][1];
        [card addSubview:kLbl];
        [card addSubview:valView];

        CGFloat gap = (i == 0) ? 18 : 12;
        [NSLayoutConstraint activateConstraints:@[
            [kLbl.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
            [kLbl.topAnchor constraintEqualToAnchor:prev.bottomAnchor constant:gap],
            [kLbl.widthAnchor constraintEqualToConstant:120],

            [valView.leadingAnchor constraintEqualToAnchor:kLbl.trailingAnchor constant:12],
            [valView.trailingAnchor constraintEqualToAnchor:card.trailingAnchor constant:-18],
            [valView.centerYAnchor constraintEqualToAnchor:kLbl.centerYAnchor],
        ]];
        prev = kLbl;
    }

    [NSLayoutConstraint activateConstraints:@[
        [self.statusBigDot.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [self.statusBigDot.topAnchor constraintEqualToAnchor:card.topAnchor constant:18],
        [self.statusBigDot.widthAnchor constraintEqualToConstant:12],
        [self.statusBigDot.heightAnchor constraintEqualToConstant:12],

        [self.statusStateValue.leadingAnchor constraintEqualToAnchor:self.statusBigDot.trailingAnchor constant:10],
        [self.statusStateValue.centerYAnchor constraintEqualToAnchor:self.statusBigDot.centerYAnchor],

        [prev.bottomAnchor constraintEqualToAnchor:card.bottomAnchor constant:-18],
    ]];

    self.statusToggleBtn = sh_make_button(@"Pause Server", @"pause.circle", self, @selector(onToggleServerClicked:));
    self.statusToggleBtn.keyEquivalent = @"";
    NSButton *restartBtn = sh_make_button(@"Restart Server", @"arrow.triangle.2.circlepath", self, @selector(onRestartServerClicked:));
    NSButton *photosBtn = sh_make_button(@"Open Photos Folder", @"folder", self, @selector(onOpenPhotosClicked:));

    [container addSubview:self.statusToggleBtn];
    [container addSubview:restartBtn];
    [container addSubview:photosBtn];

    [NSLayoutConstraint activateConstraints:@[
        [title.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [title.topAnchor constraintEqualToAnchor:container.topAnchor constant:22],

        [card.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [card.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [card.topAnchor constraintEqualToAnchor:title.bottomAnchor constant:16],

        [self.statusToggleBtn.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [self.statusToggleBtn.topAnchor constraintEqualToAnchor:card.bottomAnchor constant:18],

        [restartBtn.leadingAnchor constraintEqualToAnchor:self.statusToggleBtn.trailingAnchor constant:10],
        [restartBtn.centerYAnchor constraintEqualToAnchor:self.statusToggleBtn.centerYAnchor],

        [photosBtn.leadingAnchor constraintEqualToAnchor:restartBtn.trailingAnchor constant:10],
        [photosBtn.centerYAnchor constraintEqualToAnchor:self.statusToggleBtn.centerYAnchor],
    ]];

    return container;
}

#pragma mark - Tab 3: Settings

- (NSView *)buildSettingsTab {
    NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];

    NSTextField *title = sh_make_label(@"Settings", 20, NSFontWeightBold, [NSColor labelColor]);
    [container addSubview:title];

    NSBox *card = sh_make_card();
    [container addSubview:card];

    NSTextField *dirLbl = sh_make_label(@"Sync Directory", 13, NSFontWeightMedium, [NSColor labelColor]);
    self.settingsSyncDirField = [[NSTextField alloc] initWithFrame:NSZeroRect];
    self.settingsSyncDirField.translatesAutoresizingMaskIntoConstraints = NO;
    self.settingsSyncDirField.editable = NO;
    self.settingsSyncDirField.selectable = YES;
    self.settingsSyncDirField.font = [NSFont monospacedSystemFontOfSize:12 weight:NSFontWeightRegular];
    NSButton *chooseBtn = sh_make_button(@"Choose Folder…", @"folder.badge.plus", self, @selector(onPickFolderClicked:));

    NSTextField *orgLbl = sh_make_label(@"Folder Organization", 13, NSFontWeightMedium, [NSColor labelColor]);
    self.settingsFolderOrgPopup = [[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO];
    self.settingsFolderOrgPopup.translatesAutoresizingMaskIntoConstraints = NO;
    [self.settingsFolderOrgPopup addItemsWithTitles:@[
        @"By Device Name (Default)",
        @"By Year / Month (YYYY/MM)",
        @"By Year / Month / Day (YYYY/MM/DD)",
    ]];

    NSTextField *portLbl = sh_make_label(@"Preferred Port", 13, NSFontWeightMedium, [NSColor labelColor]);
    self.settingsPortField = [[NSTextField alloc] initWithFrame:NSZeroRect];
    self.settingsPortField.translatesAutoresizingMaskIntoConstraints = NO;
    self.settingsPortField.placeholderString = @":50005";

    self.settingsAutoStartCheckbox = [NSButton checkboxWithTitle:@"Launch SnapHaven Server automatically at login" target:nil action:nil];
    self.settingsAutoStartCheckbox.translatesAutoresizingMaskIntoConstraints = NO;

    [card addSubview:dirLbl];
    [card addSubview:self.settingsSyncDirField];
    [card addSubview:chooseBtn];
    [card addSubview:orgLbl];
    [card addSubview:self.settingsFolderOrgPopup];
    [card addSubview:portLbl];
    [card addSubview:self.settingsPortField];
    [card addSubview:self.settingsAutoStartCheckbox];

    [NSLayoutConstraint activateConstraints:@[
        [dirLbl.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [dirLbl.topAnchor constraintEqualToAnchor:card.topAnchor constant:18],

        [chooseBtn.trailingAnchor constraintEqualToAnchor:card.trailingAnchor constant:-18],
        [chooseBtn.topAnchor constraintEqualToAnchor:dirLbl.bottomAnchor constant:6],

        [self.settingsSyncDirField.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [self.settingsSyncDirField.trailingAnchor constraintEqualToAnchor:chooseBtn.leadingAnchor constant:-10],
        [self.settingsSyncDirField.centerYAnchor constraintEqualToAnchor:chooseBtn.centerYAnchor],

        [orgLbl.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [orgLbl.topAnchor constraintEqualToAnchor:chooseBtn.bottomAnchor constant:18],

        [self.settingsFolderOrgPopup.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [self.settingsFolderOrgPopup.topAnchor constraintEqualToAnchor:orgLbl.bottomAnchor constant:6],
        [self.settingsFolderOrgPopup.widthAnchor constraintEqualToConstant:280],

        [portLbl.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [portLbl.topAnchor constraintEqualToAnchor:self.settingsFolderOrgPopup.bottomAnchor constant:18],

        [self.settingsPortField.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [self.settingsPortField.topAnchor constraintEqualToAnchor:portLbl.bottomAnchor constant:6],
        [self.settingsPortField.widthAnchor constraintEqualToConstant:140],

        [self.settingsAutoStartCheckbox.leadingAnchor constraintEqualToAnchor:card.leadingAnchor constant:18],
        [self.settingsAutoStartCheckbox.topAnchor constraintEqualToAnchor:self.settingsPortField.bottomAnchor constant:20],
        [self.settingsAutoStartCheckbox.bottomAnchor constraintEqualToAnchor:card.bottomAnchor constant:-18],
    ]];

    NSButton *saveBtn = sh_make_button(@"Save & Apply", @"checkmark.circle", self, @selector(onSaveSettingsClicked:));
    saveBtn.keyEquivalent = @"\r";
    self.settingsFeedbackLabel = sh_make_wrapping_label(@"", 12, [NSColor secondaryLabelColor]);

    [container addSubview:saveBtn];
    [container addSubview:self.settingsFeedbackLabel];

    [NSLayoutConstraint activateConstraints:@[
        [title.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [title.topAnchor constraintEqualToAnchor:container.topAnchor constant:22],

        [card.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [card.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [card.topAnchor constraintEqualToAnchor:title.bottomAnchor constant:16],

        [saveBtn.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [saveBtn.topAnchor constraintEqualToAnchor:card.bottomAnchor constant:16],

        [self.settingsFeedbackLabel.leadingAnchor constraintEqualToAnchor:saveBtn.trailingAnchor constant:14],
        [self.settingsFeedbackLabel.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [self.settingsFeedbackLabel.centerYAnchor constraintEqualToAnchor:saveBtn.centerYAnchor],
    ]];

    return container;
}

#pragma mark - Tab 4: Live Logs

- (NSView *)buildLogsTab {
    NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];

    NSTextField *title = sh_make_label(@"Live Logs", 20, NSFontWeightBold, [NSColor labelColor]);
    NSButton *copyBtn = sh_make_button(@"Copy All", @"doc.on.doc", self, @selector(onCopyLogsClicked:));
    NSButton *clearBtn = sh_make_button(@"Clear View", @"trash", self, @selector(onClearLogsClicked:));

    [container addSubview:title];
    [container addSubview:copyBtn];
    [container addSubview:clearBtn];

    NSScrollView *scroll = [NSTextView scrollableTextView];
    scroll.translatesAutoresizingMaskIntoConstraints = NO;
    scroll.borderType = NSBezelBorder;

    self.logsTextView = (NSTextView *)scroll.documentView;
    self.logsTextView.editable = NO;
    self.logsTextView.selectable = YES;
    self.logsTextView.font = [NSFont monospacedSystemFontOfSize:11.5 weight:NSFontWeightRegular];
    self.logsTextView.textColor = [NSColor labelColor];
    self.logsTextView.backgroundColor = [NSColor textBackgroundColor];
    self.logsTextView.textContainerInset = NSMakeSize(8, 8);

    [container addSubview:scroll];

    [NSLayoutConstraint activateConstraints:@[
        [title.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [title.topAnchor constraintEqualToAnchor:container.topAnchor constant:22],

        [clearBtn.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [clearBtn.centerYAnchor constraintEqualToAnchor:title.centerYAnchor],

        [copyBtn.trailingAnchor constraintEqualToAnchor:clearBtn.leadingAnchor constant:-8],
        [copyBtn.centerYAnchor constraintEqualToAnchor:title.centerYAnchor],

        [scroll.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:24],
        [scroll.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-24],
        [scroll.topAnchor constraintEqualToAnchor:title.bottomAnchor constant:16],
        [scroll.bottomAnchor constraintEqualToAnchor:container.bottomAnchor constant:-20],
    ]];

    return container;
}

#pragma mark - State Updates

- (void)applyStateDict:(NSDictionary *)state qrImage:(NSImage *)qrImage {
    if (state == nil) return;

    BOOL running = [state[@"running"] boolValue];
    self.currentRunning = running;
    self.currentGRPCTarget = state[@"grpc_target"] ?: @"";
    self.currentFingerprint = state[@"ca_fingerprint"] ?: @"";
    self.currentServerURL = state[@"server_url"] ?: @"";

    NSString *version = state[@"version"] ?: @"";
    NSString *syncDir = state[@"sync_directory"] ?: @"";
    NSString *folderOrg = state[@"folder_organization"] ?: @"device";
    NSString *prefPort = state[@"preferred_port"] ?: @":50005";
    BOOL autoStart = [state[@"auto_start_on_boot"] boolValue];
    NSInteger boundPort = [state[@"bound_port"] integerValue];
    NSInteger activeDevs = [state[@"active_device_count"] integerValue];
    NSInteger totalDevs = [state[@"total_device_count"] integerValue];
    NSString *updateStatus = state[@"update_status_text"] ?: @"";

    self.sidebarVersionLabel.stringValue = version.length > 0 ? version : @"Server";

    NSColor *dotColor = running ? [NSColor systemGreenColor] : [NSColor systemOrangeColor];
    self.sidebarStatusDot.layer.backgroundColor = dotColor.CGColor;
    self.sidebarStatusLabel.stringValue = running ? @"Server Running" : @"Server Paused";
    self.sidebarToggleBtn.title = running ? @"Pause Server" : @"Start Server";
    NSImage *toggleImg = [NSImage imageWithSystemSymbolName:(running ? @"pause.circle" : @"play.circle") accessibilityDescription:nil];
    if (toggleImg) {
        self.sidebarToggleBtn.image = toggleImg;
        self.statusToggleBtn.image = toggleImg;
    }

    // Pairing tab
    if (qrImage != nil) {
        self.qrImageView.image = qrImage;
    }
    self.pairingTargetValue.stringValue = self.currentGRPCTarget.length > 0 ? self.currentGRPCTarget : @"—";
    self.pairingFPValue.stringValue = self.currentFingerprint.length > 0 ? self.currentFingerprint : @"—";
    self.pairingURLValue.stringValue = self.currentServerURL.length > 0 ? self.currentServerURL : @"—";

    // Status tab
    self.statusBigDot.layer.backgroundColor = dotColor.CGColor;
    self.statusStateValue.stringValue = running ? @"Running (mTLS gRPC)" : @"Paused (Sync Suspended)";
    self.statusToggleBtn.title = running ? @"Pause Server" : @"Start Server";
    self.statusPortValue.stringValue = boundPort > 0 ? [NSString stringWithFormat:@":%ld", (long)boundPort] : @"—";
    self.statusURLValue.stringValue = self.currentServerURL.length > 0 ? self.currentServerURL : @"—";
    self.statusSyncDirValue.stringValue = syncDir.length > 0 ? syncDir : @"—";
    self.statusDevicesValue.stringValue = [NSString stringWithFormat:@"%ld active (%ld total)", (long)activeDevs, (long)totalDevs];
    self.statusVersionValue.stringValue = version.length > 0 ? version : @"—";
    self.statusUpdateValue.stringValue = updateStatus.length > 0 ? updateStatus : @"—";

    // Settings tab (always update read-only syncDir; preserve in-progress edits unless initial load)
    self.settingsSyncDirField.stringValue = syncDir;
    if (!self.settingsLoadedOnce) {
        self.settingsLoadedOnce = YES;
        self.settingsPortField.stringValue = prefPort;
        self.settingsAutoStartCheckbox.state = autoStart ? NSControlStateValueOn : NSControlStateValueOff;
        if ([folderOrg isEqualToString:@"year_month"]) {
            [self.settingsFolderOrgPopup selectItemAtIndex:1];
        } else if ([folderOrg isEqualToString:@"year_month_day"]) {
            [self.settingsFolderOrgPopup selectItemAtIndex:2];
        } else {
            [self.settingsFolderOrgPopup selectItemAtIndex:0];
        }
    }

    // Devices tab
    NSArray *devs = state[@"devices"];
    self.devicesData = [devs isKindOfClass:[NSArray class]] ? devs : @[];
    self.devicesEmptyLabel.hidden = (self.devicesData.count > 0);
    [self.devicesTable reloadData];
    [self updateDeviceActionButtons];
}

- (void)setLogsText:(NSString *)text {
    if (self.logsTextView == nil) return;
    self.logsTextView.string = text ?: @"";
    [self.logsTextView scrollToEndOfDocument:nil];
}

- (void)appendLogLine:(NSString *)line {
    if (self.logsTextView == nil || line == nil) return;
    NSTextStorage *storage = self.logsTextView.textStorage;
    if (storage.length > 200000) {
        [storage deleteCharactersInRange:NSMakeRange(0, 50000)];
    }
    NSDictionary *attrs = @{
        NSFontAttributeName: [NSFont monospacedSystemFontOfSize:11.5 weight:NSFontWeightRegular],
        NSForegroundColorAttributeName: [NSColor labelColor],
    };
    NSAttributedString *attrLine = [[NSAttributedString alloc] initWithString:line attributes:attrs];
    [storage appendAttributedString:attrLine];
    [self.logsTextView scrollToEndOfDocument:nil];
}

- (void)showSettingsFeedback:(NSString *)msg isError:(BOOL)isError {
    self.settingsFeedbackLabel.stringValue = msg ?: @"";
    self.settingsFeedbackLabel.textColor = isError ? [NSColor systemRedColor] : [NSColor systemGreenColor];
}

#pragma mark - NSTableViewDataSource & Delegate

- (NSInteger)numberOfRowsInTableView:(NSTableView *)tableView {
    (void)tableView;
    return (NSInteger)self.devicesData.count;
}

- (NSView *)tableView:(NSTableView *)tableView viewForTableColumn:(NSTableColumn *)tableColumn row:(NSInteger)row {
    if (row < 0 || row >= (NSInteger)self.devicesData.count) return nil;
    NSDictionary *dev = self.devicesData[row];
    NSString *ident = tableColumn.identifier;

    NSTableCellView *cell = [tableView makeViewWithIdentifier:ident owner:self];
    if (cell == nil) {
        cell = [[NSTableCellView alloc] initWithFrame:NSZeroRect];
        cell.identifier = ident;
        NSTextField *tf = sh_make_label(@"", 12.5, NSFontWeightRegular, [NSColor labelColor]);
        cell.textField = tf;
        [cell addSubview:tf];
        [NSLayoutConstraint activateConstraints:@[
            [tf.leadingAnchor constraintEqualToAnchor:cell.leadingAnchor constant:4],
            [tf.trailingAnchor constraintEqualToAnchor:cell.trailingAnchor constant:-4],
            [tf.centerYAnchor constraintEqualToAnchor:cell.centerYAnchor],
        ]];
    }

    BOOL revoked = [dev[@"revoked"] boolValue];
    if ([ident isEqualToString:@"name"]) {
        cell.textField.stringValue = dev[@"name"] ?: @"";
        cell.textField.textColor = [NSColor labelColor];
    } else if ([ident isEqualToString:@"model"]) {
        cell.textField.stringValue = dev[@"device_model"] ?: @"";
        cell.textField.textColor = [NSColor secondaryLabelColor];
    } else if ([ident isEqualToString:@"status"]) {
        cell.textField.stringValue = revoked ? @"Revoked" : @"Active";
        cell.textField.textColor = revoked ? [NSColor systemRedColor] : [NSColor systemGreenColor];
    } else if ([ident isEqualToString:@"last_seen"]) {
        cell.textField.stringValue = dev[@"last_seen_at"] ?: @"";
        cell.textField.textColor = [NSColor secondaryLabelColor];
    } else if ([ident isEqualToString:@"paired"]) {
        cell.textField.stringValue = dev[@"paired_at"] ?: @"";
        cell.textField.textColor = [NSColor secondaryLabelColor];
    }
    return cell;
}

- (void)tableViewSelectionDidChange:(NSNotification *)notification {
    (void)notification;
    [self updateDeviceActionButtons];
}

- (NSDictionary *)selectedDevice {
    NSInteger row = self.devicesTable.selectedRow;
    if (row < 0 || row >= (NSInteger)self.devicesData.count) {
        return nil;
    }
    return self.devicesData[row];
}

- (void)updateDeviceActionButtons {
    NSDictionary *dev = [self selectedDevice];
    BOOL hasSel = (dev != nil);
    self.renameDeviceBtn.enabled = hasSel;
    self.revokeDeviceBtn.enabled = hasSel;
    self.deleteDeviceBtn.enabled = hasSel;
    if (hasSel) {
        BOOL revoked = [dev[@"revoked"] boolValue];
        self.revokeDeviceBtn.title = revoked ? @"Restore Access" : @"Revoke Access";
    } else {
        self.revokeDeviceBtn.title = @"Revoke Access";
    }
}

#pragma mark - Actions

- (void)onRefreshNetworkClicked:(id)sender { (void)sender; go_sh_refresh_network(); }
- (void)onRefreshDevicesClicked:(id)sender { (void)sender; go_sh_request_refresh(); }
- (void)onToggleServerClicked:(id)sender   { (void)sender; go_sh_toggle_server(); }
- (void)onRestartServerClicked:(id)sender  { (void)sender; go_sh_restart_server(); }
- (void)onOpenPhotosClicked:(id)sender     { (void)sender; go_sh_open_photos_folder(); }
- (void)onPickFolderClicked:(id)sender     { (void)sender; go_sh_pick_sync_folder(); }
- (void)onAboutClicked:(id)sender          { (void)sender; go_sh_show_about(); }
- (void)onQuitClicked:(id)sender           { (void)sender; go_sh_quit_app(); }
- (void)onOpenSettingsMenu:(id)sender      { (void)sender; [self showWindowAndSelectTab:3]; }

- (void)copyStringToPasteboard:(NSString *)str {
    if (str.length == 0) return;
    NSPasteboard *pb = [NSPasteboard generalPasteboard];
    [pb clearContents];
    [pb setString:str forType:NSPasteboardTypeString];
}

- (void)onCopyTargetClicked:(id)sender {
    (void)sender;
    [self copyStringToPasteboard:self.currentGRPCTarget];
}

- (void)onCopyFPClicked:(id)sender {
    (void)sender;
    [self copyStringToPasteboard:self.currentFingerprint];
}

- (void)onCopyURLClicked:(id)sender {
    (void)sender;
    [self copyStringToPasteboard:self.currentServerURL];
}

- (void)onCopyLogsClicked:(id)sender {
    (void)sender;
    [self copyStringToPasteboard:self.logsTextView.string];
}

- (void)onClearLogsClicked:(id)sender {
    (void)sender;
    self.logsTextView.string = @"";
}

- (void)onSaveSettingsClicked:(id)sender {
    (void)sender;
    NSString *org = @"device";
    NSInteger idx = self.settingsFolderOrgPopup.indexOfSelectedItem;
    if (idx == 1) org = @"year_month";
    else if (idx == 2) org = @"year_month_day";

    NSString *port = self.settingsPortField.stringValue ?: @":50005";
    int autoStart = (self.settingsAutoStartCheckbox.state == NSControlStateValueOn) ? 1 : 0;

    self.settingsFeedbackLabel.stringValue = @"Saving…";
    self.settingsFeedbackLabel.textColor = [NSColor secondaryLabelColor];
    go_sh_save_settings((char *)[org UTF8String], (char *)[port UTF8String], autoStart);
}

- (void)onRenameDeviceClicked:(id)sender {
    (void)sender;
    NSDictionary *dev = [self selectedDevice];
    if (dev == nil) return;
    NSString *serial = dev[@"serial_number"] ?: @"";
    NSString *currentName = dev[@"name"] ?: @"";

    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Rename Paired Device";
    alert.informativeText = @"Enter a friendly name for this device:";
    [alert addButtonWithTitle:@"Rename"];
    [alert addButtonWithTitle:@"Cancel"];

    NSTextField *input = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 260, 24)];
    input.stringValue = currentName;
    alert.accessoryView = input;
    alert.window.initialFirstResponder = input;

    if ([alert runModal] == NSAlertFirstButtonReturn) {
        NSString *newName = [input.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
        if (newName.length > 0) {
            go_sh_rename_device((char *)[serial UTF8String], (char *)[newName UTF8String]);
        }
    }
}

- (void)onToggleRevokeDeviceClicked:(id)sender {
    (void)sender;
    NSDictionary *dev = [self selectedDevice];
    if (dev == nil) return;
    NSString *serial = dev[@"serial_number"] ?: @"";
    BOOL currentlyRevoked = [dev[@"revoked"] boolValue];
    go_sh_toggle_revoke_device((char *)[serial UTF8String], currentlyRevoked ? 0 : 1);
}

- (void)onDeleteDeviceClicked:(id)sender {
    (void)sender;
    NSDictionary *dev = [self selectedDevice];
    if (dev == nil) return;
    NSString *serial = dev[@"serial_number"] ?: @"";
    NSString *name = dev[@"name"] ?: serial;

    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = [NSString stringWithFormat:@"Remove \"%@\"?", name];
    alert.informativeText = @"This removes the device record from SnapHaven Server. You can re-pair it anytime by scanning the QR code.";
    alert.alertStyle = NSAlertStyleWarning;
    [alert addButtonWithTitle:@"Remove"];
    [alert addButtonWithTitle:@"Cancel"];

    if ([alert runModal] == NSAlertFirstButtonReturn) {
        go_sh_delete_device((char *)[serial UTF8String]);
    }
}

@end

#pragma mark - C Entry Points

void sh_ui_init_and_show(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController == nil) {
                gSHController = [[SHMainWindowController alloc] init];
            }
            [gSHController setupAndShow];
        }
    });
}

void sh_ui_show_tab(int tabIndex) {
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController == nil) {
                gSHController = [[SHMainWindowController alloc] init];
                [gSHController setupAndShow];
            }
            [gSHController showWindowAndSelectTab:(NSInteger)tabIndex];
        }
    });
}

void sh_ui_refresh_state(const char *stateJSON, const void *qrPNG, int qrPNGLen) {
    if (stateJSON == NULL) return;
    NSString *jsonStr = [NSString stringWithUTF8String:stateJSON];
    NSData *qrData = (qrPNG != NULL && qrPNGLen > 0) ? [NSData dataWithBytes:qrPNG length:(NSUInteger)qrPNGLen] : nil;

    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController == nil) return;
            NSData *data = [jsonStr dataUsingEncoding:NSUTF8StringEncoding];
            if (data == nil) return;
            NSError *err = nil;
            id obj = [NSJSONSerialization JSONObjectWithData:data options:0 error:&err];
            if (err != nil || ![obj isKindOfClass:[NSDictionary class]]) return;
            NSImage *qrImg = (qrData != nil) ? [[NSImage alloc] initWithData:qrData] : nil;
            [gSHController applyStateDict:(NSDictionary *)obj qrImage:qrImg];
        }
    });
}

void sh_ui_set_logs(const char *allLogs) {
    if (allLogs == NULL) return;
    NSString *str = [NSString stringWithUTF8String:allLogs];
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController != nil) {
                [gSHController setLogsText:str];
            }
        }
    });
}

void sh_ui_append_log(const char *line) {
    if (line == NULL) return;
    NSString *str = [NSString stringWithUTF8String:line];
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController != nil) {
                [gSHController appendLogLine:str];
            }
        }
    });
}

void sh_ui_show_settings_feedback(const char *msg, int isError) {
    if (msg == NULL) return;
    NSString *str = [NSString stringWithUTF8String:msg];
    dispatch_async(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            if (gSHController != nil) {
                [gSHController showSettingsFeedback:str isError:(isError != 0)];
            }
        }
    });
}

void sh_ui_activate_existing_instance(void) {
    @autoreleasepool {
        [[NSDistributedNotificationCenter defaultCenter]
            postNotificationName:kSHDistributedShowWindowNotification
                          object:nil
                        userInfo:nil
              deliverImmediately:YES];

        NSArray<NSRunningApplication *> *apps =
            [NSRunningApplication runningApplicationsWithBundleIdentifier:@"app.snaphaven.server"];
        pid_t myPid = [[NSProcessInfo processInfo] processIdentifier];
        for (NSRunningApplication *app in apps) {
            if (app.processIdentifier != myPid) {
                [app activateWithOptions:NSApplicationActivateAllWindows];
                break;
            }
        }
    }
}
