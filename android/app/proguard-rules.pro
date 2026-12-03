# OmniProxy Android R8 / ProGuard Rules
# Preserve C-JNI bridges (Go Unified Core & hev-socks5-tunnel native library)

-keep class dev.chaindesk.core.** { *; }
-keep class hev.htproxy.TProxyService { *; }
-keepclasseswithmembernames,includedescriptorclasses class * {
    native <methods>;
}

# Preserve VPN / Daemon / Tile / Widget / Automation Android system entrypoints
-keep class dev.chaindesk.android.vpn.** { *; }
-keep class dev.chaindesk.android.ui.OmniWidgetProvider { *; }
-keep class dev.chaindesk.android.MainActivity { *; }
-keep class dev.chaindesk.android.ChainDeskApplication { *; }
-dontwarn org.conscrypt.**
-keepattributes *Annotation*,Signature,InnerClasses,EnclosingMethod
