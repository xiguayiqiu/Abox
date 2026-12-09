package com.yiqiu.gycore.abox.terminal

import android.content.Intent
import android.os.Bundle
import android.os.Environment
import android.os.Handler
import android.os.Looper
import android.view.View
import android.widget.TextView
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.FileProvider
import com.google.android.material.button.MaterialButton
import com.google.android.material.materialswitch.MaterialSwitch
import com.google.android.material.progressindicator.LinearProgressIndicator
import com.google.android.material.slider.Slider
import java.io.File

/** 终端设置页：外观（主题/字体/字号）、光标、反馈与缓冲（响铃/回滚）、行为（特殊按键表/转屏 stty）。 */
class SettingsActivity : AppCompatActivity() {

    private lateinit var prefs: Prefs

    private lateinit var valTheme: TextView
    private lateinit var valLanguage: TextView
    private lateinit var valFont: TextView
    private lateinit var valFontSize: TextView
    private lateinit var valCursor: TextView
    private lateinit var valBell: TextView
    private lateinit var valScrollback: TextView
    private lateinit var valSpecialKeys: TextView
    private lateinit var valFontStore: TextView
    private lateinit var sliderFont: Slider
    private lateinit var sliderScrollback: Slider

    override fun onCreate(savedInstanceState: Bundle?) {
        prefs = Prefs(this)
        applyTheme()
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_settings)

        findViewById<androidx.appcompat.widget.Toolbar>(R.id.toolbar).apply {
            setNavigationOnClickListener { finish() }
            padTopForStatusBars()
        }
        findViewById<android.view.View>(R.id.settings_scroll).padBottomForBars()
        window.setLightStatusBar(lightStatusBarFor(prefs.theme, resources.configuration.uiMode))

        valTheme = findViewById(R.id.val_theme)
        valLanguage = findViewById(R.id.val_language)
        valFont = findViewById(R.id.val_font)
        valFontSize = findViewById(R.id.val_font_size)
        valCursor = findViewById(R.id.val_cursor)
        valBell = findViewById(R.id.val_bell)
        valScrollback = findViewById(R.id.val_scrollback)
        valSpecialKeys = findViewById(R.id.val_special_keys)
        valFontStore = findViewById(R.id.val_font_store)
        sliderFont = findViewById(R.id.slider_font)
        sliderScrollback = findViewById(R.id.slider_scrollback)

        findViewById<android.view.View>(R.id.row_language).setOnClickListener { pickLanguage() }
        findViewById<android.view.View>(R.id.row_theme).setOnClickListener { pickTheme() }
        findViewById<android.view.View>(R.id.row_font).setOnClickListener { pickFont() }
        findViewById<android.view.View>(R.id.row_cursor_style).setOnClickListener { pickCursor() }
        findViewById<android.view.View>(R.id.row_bell).setOnClickListener { pickBell() }
        val openSpecialKeys = { startActivity(SpecialKeysActivity.intent(this)) }
        findViewById<android.view.View>(R.id.row_special_keys).setOnClickListener { openSpecialKeys() }
        findViewById<android.view.View>(R.id.btn_edit_special_keys).setOnClickListener { openSpecialKeys() }
        findViewById<android.view.View>(R.id.row_font_store).setOnClickListener {
            startActivity(FontStoreActivity.intent(this))
        }

        wireUpdate()

        // 滑杆值必须是 stepSize 的整数倍，存量偏好先对齐再挂监听，避免 setValue 抛异常
        sliderFont.value = prefs.fontSizeSp.toFloat()
        sliderFont.addOnChangeListener { _, value, fromUser ->
            if (!fromUser) return@addOnChangeListener
            prefs.fontSizeSp = value.toInt()
            valFontSize.text = getString(R.string.font_size_value, prefs.fontSizeSp)
        }

        sliderScrollback.value = snap(prefs.scrollback.toFloat(), sliderScrollback)
        sliderScrollback.addOnChangeListener { _, value, fromUser ->
            if (!fromUser) return@addOnChangeListener
            prefs.scrollback = value.toInt()
            valScrollback.text = resources.getQuantityString(
            R.plurals.scrollback_value, prefs.scrollback, prefs.scrollback
        )
        }

        findViewById<MaterialSwitch>(R.id.switch_cursor_blink).apply {
            isChecked = prefs.cursorBlink
            setOnCheckedChangeListener { _, checked -> prefs.cursorBlink = checked }
        }
        findViewById<MaterialSwitch>(R.id.switch_stty).apply {
            isChecked = prefs.sttyOnResize
            setOnCheckedChangeListener { _, checked -> prefs.sttyOnResize = checked }
        }

        refreshLabels()
    }

    private fun snap(v: Float, slider: Slider): Float {
        val step = slider.stepSize
        val snapped = (v / step).toInt() * step
        return snapped.coerceIn(slider.valueFrom, slider.valueTo)
    }

    private fun refreshLabels() {
        valLanguage.text = languageLabel()
        valTheme.text = themeLabel()
        valFont.text = fontLabel()
        valFontSize.text = getString(R.string.font_size_value, prefs.fontSizeSp)
        valCursor.text = cursorLabel()
        valBell.text = bellLabel()
        valScrollback.text = resources.getQuantityString(
            R.plurals.scrollback_value, prefs.scrollback, prefs.scrollback
        )
        valSpecialKeys.text = specialKeysSummary()
        valFontStore.text = fontStoreSummary()
        sliderFont.value = prefs.fontSizeSp.toFloat()
        sliderScrollback.value = snap(prefs.scrollback.toFloat(), sliderScrollback)
    }

    /** 从子页回来重新读一遍偏好：两边只共用 SharedPreferences，没有回调通道。 */
    override fun onResume() {
        super.onResume()
        valSpecialKeys.text = specialKeysSummary()
        // 字体目录可能刚被「下载字体」页改过，标签和字体选择弹窗都要跟上
        refreshLabels()
    }

    /** 跟出厂表逐颗比对（顺序也算），一样才算「默认」。 */
    private fun specialKeysSummary(): String {
        val keys = SpecialKeys.decode(prefs.specialKeys)
        val res = if (keys == SpecialKeys.DEFAULT) R.string.special_keys_default else R.string.special_keys_custom
        return getString(res, keys.size)
    }

    /**
     * 字体目录摘要。没权限时目录列出来是空的（系统不报错），
     * 所以这里必须把「扫不到」和「没有字体」分开说，否则用户只会以为功能坏了。
     */
    private fun fontStoreSummary(): String {
        if (!StoragePerm.hasAccess(this)) return getString(R.string.font_store_no_perm)
        val n = UserFonts.list().size
        if (n == 0) return getString(R.string.font_store_empty)
        return resources.getQuantityString(R.plurals.font_store_count, n, n)
    }

    private fun choice(names: Array<String>, keys: Array<String>, current: String, onPick: (String) -> Unit) {
        val cur = keys.indexOf(current).coerceAtLeast(0)
        AlertDialog.Builder(this)
            .setSingleChoiceItems(names, cur) { d, which ->
                onPick(keys[which])
                d.dismiss()
                refreshLabels()
            }
            .setNegativeButton(R.string.cancel, null)
            .show()
    }

    private fun pickLanguage() = choice(
        arrayOf(getString(R.string.lang_system), getString(R.string.lang_zh), getString(R.string.lang_en)),
        arrayOf(Language.SYSTEM, Language.ZH, Language.EN), Language.current(),
    ) {
        // setApplicationLocales 会带着新配置重建本页，标签与文案在重建后自然刷新
        Language.apply(it)
    }

    private fun languageLabel() = when (Language.current()) {
        Language.ZH -> getString(R.string.lang_zh)
        Language.EN -> getString(R.string.lang_en)
        else -> getString(R.string.lang_system)
    }

    private fun pickTheme() = choice(
        arrayOf(getString(R.string.theme_dark), getString(R.string.theme_light), getString(R.string.theme_auto)),
        arrayOf("dark", "light", "auto"), prefs.theme,
    ) {
        prefs.theme = it
        recreate() // 设置页立刻换肤，不留到“下次进入”
    }

    private fun pickFont() {
        val names = mutableListOf(
            getString(R.string.font_mono), getString(R.string.font_sans), getString(R.string.font_serif),
            "0xProto Nerd Font", "JetBrains Mono Nerd Font",
        )
        val keys = mutableListOf("monospace", "sans", "serif", "0xproto", "jetbrains")
        // 用户自放/下载的字体跟在内置项后面：目录里没有就是五条，跟旧版本一模一样
        for (f in UserFonts.list()) {
            keys.add(UserFonts.keyOf(f))
            names.add(f.nameWithoutExtension)
        }
        choice(names.toTypedArray(), keys.toTypedArray(), prefs.fontFamily) { prefs.fontFamily = it }
    }

    private fun pickCursor() = choice(
        arrayOf(getString(R.string.cursor_block), getString(R.string.cursor_underline), getString(R.string.cursor_bar)),
        arrayOf("0", "1", "2"), prefs.cursorStyle.toString(),
    ) { prefs.cursorStyle = it.toInt() }

    private fun pickBell() = choice(
        arrayOf(getString(R.string.bell_silent), getString(R.string.bell_vibrate), getString(R.string.bell_sound)),
        arrayOf("silent", "vibrate", "sound"), prefs.bell,
    ) { prefs.bell = it }

    private fun themeLabel() = when (prefs.theme) {
        "light" -> getString(R.string.theme_light)
        "auto" -> getString(R.string.theme_auto)
        else -> getString(R.string.theme_dark)
    }

    private fun fontLabel() = when {
        UserFonts.isUserKey(prefs.fontFamily) -> {
            val name = UserFonts.label(prefs.fontFamily)
            // 文件被删/权限被收回时终端会回落等宽，这里得说明白，不能顶着一个用不了的名字
            if (UserFonts.exists(prefs.fontFamily)) name else getString(R.string.font_missing, name)
        }
        prefs.fontFamily == "sans" -> getString(R.string.font_sans)
        prefs.fontFamily == "serif" -> getString(R.string.font_serif)
        prefs.fontFamily == "0xproto" -> "0xProto Nerd Font"
        prefs.fontFamily == "jetbrains" -> "JetBrains Mono Nerd Font"
        else -> getString(R.string.font_mono)
    }

    private fun cursorLabel() = when (prefs.cursorStyle) {
        1 -> getString(R.string.cursor_underline)
        2 -> getString(R.string.cursor_bar)
        else -> getString(R.string.cursor_block)
    }

    private fun bellLabel() = when (prefs.bell) {
        "silent" -> getString(R.string.bell_silent)
        "sound" -> getString(R.string.bell_sound)
        else -> getString(R.string.bell_vibrate)
    }

    private fun applyTheme() {
        when (prefs.theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal)
            else -> setTheme(R.style.Theme_AboxTerminal_DayNight)
        }
    }

    // ---- 版本更新 ----

    private val main = Handler(Looper.getMainLooper())
    private var pendingApk: UpdateChecker.Asset? = null
    private var downloadedApk: File? = null

    /**
     * 检查更新只认 Abox-Terminal-<版本号>.apk（代理回退在 UpdateChecker 里）。
     * 下载落在应用外部私有目录，装完交给系统安装页——本应用不做静默安装、不碰分区。
     */
    private fun wireUpdate() {
        val current = runCatching {
            packageManager.getPackageInfo(packageName, 0).versionName
        }.getOrNull() ?: "?"
        findViewById<TextView>(R.id.val_update_current).text = current

        val latestVal = findViewById<TextView>(R.id.val_update_latest)
        val note = findViewById<TextView>(R.id.note_update)
        val checkBtn = findViewById<MaterialButton>(R.id.btn_check_update)
        val dlBtn = findViewById<MaterialButton>(R.id.btn_download_update)
        val progress = findViewById<LinearProgressIndicator>(R.id.progress_update)

        checkBtn.setOnClickListener {
            checkBtn.isEnabled = false
            latestVal.text = getString(R.string.update_checking)
            note.visibility = View.GONE
            dlBtn.visibility = View.GONE
            pendingApk = null
            Thread {
                val (releases, err) = UpdateChecker.fetchReleases()
                val hit = releases.firstOrNull { it.apk != null }
                main.post {
                    checkBtn.isEnabled = true
                    if (hit == null) {
                        latestVal.text = "-"
                        // err 为 null 说明列表拉到了，只是没有 Abox-Terminal-*.apk 资产
                        showNote(
                            note,
                            if (err == null) getString(R.string.update_no_apk)
                            else getString(R.string.update_check_failed, err)
                        )
                        return@post
                    }
                    latestVal.text = hit.tag
                    val newest = UpdateChecker.versionFromAsset(hit.apk!!.name) ?: hit.tag
                    if (UpdateChecker.cmp(newest, current) > 0) {
                        pendingApk = hit.apk
                        dlBtn.text = getString(R.string.update_download)
                        dlBtn.visibility = View.VISIBLE
                        showNote(note, getString(R.string.update_available))
                    } else {
                        showNote(note, getString(R.string.update_up_to_date))
                    }
                }
            }.start()
        }

        dlBtn.setOnClickListener {
            val asset = pendingApk
            if (asset == null) {
                downloadedApk?.let { launchInstaller(it, note) }
                return@setOnClickListener
            }
            dlBtn.isEnabled = false
            progress.visibility = View.VISIBLE
            val dir = File(getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "updates").apply { mkdirs() }
            val dest = File(dir, asset.name)
            Thread {
                val err = UpdateChecker.download(asset, dest) { done, total ->
                    val pct = if (total > 0) ((done * 100) / total).toInt() else 0
                    main.post {
                        progress.progress = pct
                        showNote(note, getString(R.string.update_downloading, pct))
                    }
                }
                main.post {
                    dlBtn.isEnabled = true
                    progress.visibility = View.GONE
                    if (err != null) {
                        showNote(note, getString(R.string.update_download_failed, err))
                    } else {
                        downloadedApk = dest
                        pendingApk = null
                        launchInstaller(dest, note)
                    }
                }
            }.start()
        }
    }

    private fun showNote(note: TextView, text: String) {
        note.text = text
        note.visibility = View.VISIBLE
    }

    /** 调起系统安装页；没放行「安装未知应用」时会失败，提示改成可重点的「打开安装页」。 */
    private fun launchInstaller(file: File, note: TextView) {
        val uri = FileProvider.getUriForFile(this, "$packageName.fileprovider", file)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        try {
            startActivity(intent)
            showNote(note, getString(R.string.update_install_hint))
        } catch (e: Exception) {
            val btn = findViewById<MaterialButton>(R.id.btn_download_update)
            btn.text = getString(R.string.update_launch_installer)
            btn.visibility = View.VISIBLE
            showNote(note, getString(R.string.update_no_installer))
        }
    }

    companion object {
        fun intent(ctx: android.content.Context) = Intent(ctx, SettingsActivity::class.java)
    }
}
