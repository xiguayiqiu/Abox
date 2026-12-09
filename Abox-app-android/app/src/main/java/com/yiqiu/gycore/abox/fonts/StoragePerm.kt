package com.yiqiu.gycore.abox.fonts

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.Settings
import androidx.core.app.ActivityCompat
import androidx.core.content.ContextCompat

/**
 * 外部存储访问：读 `/storage/emulated/0/Abox/Fonts/` 里的用户字体要用到。
 *
 * targetSdk 35 之后 Android 11+ 的分区存储让 `READ_EXTERNAL_STORAGE` 只能碰媒体文件，
 * 列一个自建目录会被系统判成「没有文件」而不是报错——所以 11+ 走「所有文件访问」，
 * 10 及以下仍用老运行时权限。这条分界是系统行为，不是本应用能选的。
 */
object StoragePerm {

    const val REQ_LEGACY = 0x401

    /** 是否已经拿到能列出自建外部目录的权限。 */
    fun hasAccess(context: Context): Boolean = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
        Environment.isExternalStorageManager()
    } else {
        ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) ==
            PackageManager.PERMISSION_GRANTED
    }

    /** Android 11+ 没有应用内弹窗，只能跳系统设置页——这不是本应用能选的形态。 */
    fun needsSettingsPage(): Boolean = Build.VERSION.SDK_INT >= Build.VERSION_CODES.R

    /** ≤10 的运行时申请；新系统返回 false（调用方改走 [settingsIntent]）。 */
    fun requestLegacy(activity: Activity): Boolean {
        if (needsSettingsPage()) return false
        ActivityCompat.requestPermissions(
            activity,
            arrayOf(
                Manifest.permission.WRITE_EXTERNAL_STORAGE,
                Manifest.permission.READ_EXTERNAL_STORAGE,
            ),
            REQ_LEGACY,
        )
        return true
    }

    /**
     * 指向本应用的「所有文件访问」开关。部分 ROM 没实现带 package 的那条 action，
     * 逐档退到通用页，再退到应用详情页——总比直接抛 ActivityNotFoundException 好。
     */
    fun settingsIntent(context: Context): Intent {
        val pkg = Uri.parse("package:" + context.packageName)
        for (action in listOf(
            Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION,
            Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION,
            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
        )) {
            val intent = Intent(action)
            // 第三条（应用详情）也要 package 数据才能落到本应用那一栏
            if (action != Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION) intent.data = pkg
            intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (context.packageManager.resolveActivity(intent, 0) != null) return intent
        }
        return Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
            data = pkg
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
}
