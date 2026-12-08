# Keep the kotlinx.serialization descriptors for every @Serializable model:
# abox's -j payloads are decoded reflectively.
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.**
-keep class com.yiqiu.gycore.abox.** { *; }
-keepclassmembers class com.yiqiu.gycore.abox.** {
    *** Companion;
    <fields>;
}
