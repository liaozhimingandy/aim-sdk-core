# AIM SDK 的 JNI 回调类必须保留，否则 R8 会裁剪 onResult/onEvent/onCommand。
-keep class im.aim.sdk.AimResultCallback { *; }
-keep class im.aim.sdk.AimNative { *; }
-keep class im.aim.sdk.AimEventCallback { *; }
-keep class im.aim.sdk.AimEngineCallback { *; }