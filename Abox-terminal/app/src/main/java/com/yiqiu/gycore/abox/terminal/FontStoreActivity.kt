package com.yiqiu.gycore.abox.terminal

import android.content.Context
import android.content.Intent
import android.graphics.Typeface
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.text.format.Formatter
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import android.widget.Toast
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.button.MaterialButton
import com.google.android.material.progressindicator.LinearProgressIndicator
import java.io.File

/**
 * 下载字体页：把 [FontCatalog] 清单里的字体放进 `/storage/emulated/0/Abox/Fonts/`，并给样张预览。
 *
 * 落进那个目录之后，「字体」那一项会自动多出这一条（[SettingsActivity.pickFont] 每次现扫目录），
 * 所以这里不改字体偏好，只管文件——两件事分开的代价是多一步选择，好处是删文件不会把偏好指空。
 *
 * 后台用 Thread + 主线程 Handler：本应用只依赖 appcompat 与 material，没有协程，
 * 与 [MainActivity] 拉实例列表的写法保持一致，不为一页 UI 引一套依赖。
 */
class FontStoreActivity : AppCompatActivity() {

    companion object {
        fun intent(context: Context) = Intent(context, FontStoreActivity::class.java)

        /** 进度回调节流：64KB 一块，不节流会把主线程刷死在重排上。 */
        private const val THROTTLE_MS = 200L
    }

    /** 一款字体在界面上的临时状态；清单本身不可变，状态只活在这一页。 */
    private class Row(val entry: FontCatalog.Entry) {
        var downloading = false
        var done = 0L
        var total = 0L
        var error: String? = null
        var applyAfterDownload = false

        fun installed(): Boolean = FontCatalog.fileFor(entry).isFile
        fun position(): Int = FontCatalog.ENTRIES.indexOf(entry)
    }

    private lateinit var prefs: Prefs
    private val main = Handler(Looper.getMainLooper())
    private val rows = FontCatalog.ENTRIES.map { Row(it) }
    private lateinit var adapter: FontAdapter
    private lateinit var dirText: TextView
    private lateinit var permText: TextView
    private lateinit var grantBtn: MaterialButton

    override fun onCreate(savedInstanceState: Bundle?) {
        prefs = Prefs(this)
        applyTheme()
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_font_store)

        findViewById<MaterialToolbar>(R.id.toolbar).apply {
            setNavigationOnClickListener { finish() }
            padTopForStatusBars()
        }
        window.setLightStatusBar(lightStatusBarFor(prefs.theme, resources.configuration.uiMode))

        dirText = findViewById(R.id.font_store_dir)
        permText = findViewById(R.id.font_store_perm)
        grantBtn = findViewById(R.id.btn_grant_storage)
        grantBtn.setOnClickListener { askStorage() }
        findViewById<TextView>(R.id.font_store_footer).text =
            getString(R.string.font_store_footer, UserFonts.path)
        findViewById<View>(R.id.font_store_footer).padBottomForBars()

        val list = findViewById<RecyclerView>(R.id.font_list)
        list.layoutManager = LinearLayoutManager(this)
        adapter = FontAdapter()
        list.adapter = adapter

        refreshStatus()
    }

    /** 从系统设置页授权回来，或从文件管理器放完字体回来，状态都要跟上。 */
    override fun onResume() {
        super.onResume()
        refreshStatus()
    }

    private fun applyTheme() {
        when (prefs.theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal)
            else -> setTheme(R.style.Theme_AboxTerminal_DayNight)
        }
    }

    private fun refreshStatus() {
        val granted = StoragePerm.hasAccess(this)
        val n = if (granted) UserFonts.list().size else 0
        dirText.text = getString(R.string.font_store_dir_state, UserFonts.path, n)
        permText.visibility = if (granted) View.GONE else View.VISIBLE
        grantBtn.visibility = if (granted) View.GONE else View.VISIBLE
        // 「已下载」是按目录里有没有文件判的，权限一变结论就全变
        adapter.notifyDataSetChanged()
    }

    private fun askStorage() {
        if (!StoragePerm.needsSettingsPage()) {
            StoragePerm.requestLegacy(this)
            return
        }
        try {
            startActivity(StoragePerm.settingsIntent(this))
        } catch (_: Exception) {
            toast(getString(R.string.storage_perm_fail))
        }
    }

    // ---------------------------------------------------------------- 下载

    private fun startDownload(row: Row, applyAfter: Boolean) {
        if (row.downloading) return
        row.applyAfterDownload = applyAfter
        if (!StoragePerm.hasAccess(this)) {
            toast(getString(R.string.font_store_no_perm))
            return
        }
        if (!UserFonts.ensureDir()) {
            toast(getString(R.string.font_mkdir_fail, UserFonts.path))
            return
        }
        val pos = row.position()
        row.downloading = true
        row.error = null
        row.done = 0L
        row.total = row.entry.approxBytes
        adapter.notifyItemChanged(pos)

        val dest = FontCatalog.fileFor(row.entry)
        Thread {
            var last = 0L
            val err = FontDownloader.download(row.entry, dest) { done, total ->
                val now = System.currentTimeMillis()
                if (now - last >= THROTTLE_MS || (total in 1..done)) {
                    last = now
                    row.done = done
                    row.total = total
                    main.post { if (!isFinishing) adapter.notifyItemChanged(pos) }
                }
            }
            main.post {
                if (isFinishing) return@post
                row.downloading = false
                row.error = err
                if (err == null) {
                    // 正式目录里已经有了，缓存那份预览件没用了
                    File(cacheDir, "preview_" + row.entry.fileName).delete()
                    if (row.applyAfterDownload) applyFont(row) else
                        toast(getString(R.string.font_download_done, row.entry.label))
                } else {
                    toast(getString(R.string.font_download_fail, err))
                }
                adapter.notifyItemChanged(pos)
                refreshStatus()
            }
        }.start()
    }

    private fun applyFont(row: Row) {
        prefs.fontFamily = UserFonts.keyOf(FontCatalog.fileFor(row.entry))
        // 终端页在 onResume 里重跑 applyAppearance，回到终端就是新字体，不用重开会话
        toast(getString(R.string.font_applied, row.entry.label))
    }

    // ---------------------------------------------------------------- 预览

    private fun preview(row: Row) {
        val installed = FontCatalog.fileFor(row.entry).takeIf { it.isFile }
        if (installed != null) {
            showPreview(row, installed, fromCache = false)
            return
        }
        val cache = File(cacheDir, "preview_" + row.entry.fileName)
        if (cache.isFile && cache.length() > 1024) {
            showPreview(row, cache, fromCache = true)
            return
        }
        val dlg = AlertDialog.Builder(this)
            .setTitle(row.entry.label)
            .setMessage(R.string.font_preview_fetching)
            .setNegativeButton(R.string.cancel, null)
            .show()
        Thread {
            var lastPct = -1
            val err = FontDownloader.download(row.entry, cache) { done, total ->
                if (total <= 0) return@download
                val pct = (done * 100 / total).toInt()
                val now = System.currentTimeMillis()
                if (pct != lastPct && now - lastFetchMs >= THROTTLE_MS) {
                    lastPct = pct
                    lastFetchMs = now
                    main.post { if (!isFinishing) dlg.setMessage(getString(R.string.font_preview_fetching_pct, pct)) }
                }
            }
            main.post {
                if (isFinishing) return@post
                dlg.dismiss()
                if (err == null) showPreview(row, cache, fromCache = true) else
                    toast(getString(R.string.font_preview_fail, err))
            }
        }.start()
    }

    private var lastFetchMs = 0L

    private fun showPreview(row: Row, file: File, fromCache: Boolean) {
        val tf = runCatching { Typeface.createFromFile(file) }.getOrNull()
        if (tf == null) {
            toast(getString(R.string.font_preview_broken))
            return
        }
        val content = LayoutInflater.from(this).inflate(R.layout.dialog_font_preview, null)
        val samples = listOf<Int>(
            R.id.sample_letters, R.id.sample_symbols, R.id.sample_code,
            R.id.sample_ambiguous, R.id.sample_cjk,
        )
        for (id in samples) content.findViewById<TextView>(id).typeface = tf
        // 拉丁字体画中文只会拿到系统后备字形，摆在那儿是误导
        if (!row.entry.cjk) {
            content.findViewById<TextView>(R.id.sample_cjk_label).visibility = View.GONE
            content.findViewById<TextView>(R.id.sample_cjk).visibility = View.GONE
        }
        content.findViewById<TextView>(R.id.preview_note).text = getString(
            R.string.font_preview_note, row.entry.note,
            Formatter.formatShortFileSize(this, file.length()),
            getString(if (fromCache) R.string.font_preview_cached else R.string.font_preview_local),
        )
        AlertDialog.Builder(this)
            .setTitle(row.entry.label)
            .setView(content)
            .setPositiveButton(
                if (fromCache) R.string.font_download_and_use else R.string.font_use,
            ) { _, _ ->
                if (fromCache) startDownload(row, applyAfter = true) else applyFont(row)
            }
            .setNegativeButton(R.string.cancel, null)
            .show()
    }

    private fun toast(msg: String) = Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()

    // ---------------------------------------------------------------- 列表

    private inner class FontAdapter : RecyclerView.Adapter<FontVH>() {
        override fun getItemCount(): Int = rows.size
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): FontVH = FontVH(
            LayoutInflater.from(parent.context).inflate(R.layout.item_font_store, parent, false),
        )

        override fun onBindViewHolder(holder: FontVH, position: Int) = holder.bind(rows[position])
    }

    private inner class FontVH(view: View) : RecyclerView.ViewHolder(view) {
        private val name: TextView = view.findViewById(R.id.font_name)
        private val size: TextView = view.findViewById(R.id.font_size)
        private val note: TextView = view.findViewById(R.id.font_note)
        private val progress: LinearProgressIndicator = view.findViewById(R.id.font_progress)
        private val state: TextView = view.findViewById(R.id.font_state)
        private val btnPreview: MaterialButton = view.findViewById(R.id.btn_preview)
        private val btnDownload: MaterialButton = view.findViewById(R.id.btn_download)

        fun bind(row: Row) {
            val ctx = itemView.context
            name.text = row.entry.label
            size.text = Formatter.formatShortFileSize(ctx, row.entry.approxBytes)
            note.text = row.entry.note

            progress.visibility = if (row.downloading) View.VISIBLE else View.GONE
            if (row.downloading) {
                progress.isIndeterminate = false
                val pct = if (row.total > 0) (row.done * 100 / row.total).toInt() else 0
                progress.setProgressCompat(pct.coerceIn(0, 100), true)
            }

            val err = row.error
            state.visibility = if (err == null) View.GONE else View.VISIBLE
            if (err != null) state.text = err

            btnDownload.isEnabled = !row.downloading
            btnPreview.isEnabled = !row.downloading
            btnDownload.setText(if (row.installed()) R.string.font_redownload else R.string.font_download)
            btnDownload.setOnClickListener { startDownload(row, applyAfter = false) }
            btnPreview.setOnClickListener { preview(row) }
        }
    }
}
