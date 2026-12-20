# Add project specific ProGuard rules here.
# You can control the set of applied configuration files using the
# proguardFiles setting in build.gradle.
#
# For more details, see
#   http://developer.android.com/guide/developing/tools/proguard.html

# If your project uses WebView with JS, uncomment the following
# and specify the fully qualified class name to the JavaScript interface
# class:
#-keepclassmembers class fqcn.of.javascript.interface.for.webview {
#   public *;
#}

# Uncomment this to preserve the line number information for
# debugging stack traces.
#-keepattributes SourceFile,LineNumberTable

# If you keep the line number information, uncomment this to
# hide the original source file name.
#-renamesourcefileattribute SourceFile

# Keep Gson-serialized API and offline data models when R8 minification is enabled
-keep class com.example.imeji.MediaFile { *; }
-keep class com.example.imeji.PaginatedFileResponse { *; }
-keep class com.example.imeji.GroupInfo { *; }
-keep class com.example.imeji.ScanStatusResponse { *; }
-keep class com.example.imeji.CleanupResponse { *; }
-keep class com.example.imeji.DeleteResponse { *; }
-keep class com.example.imeji.data.OfflineMediaItem { *; }
-keep class com.example.imeji.ServerConfig { *; }
