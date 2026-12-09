package com.yiqiu.gycore.abox.terminal

import android.content.DialogInterface
import android.content.Intent
import android.os.Bundle
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import android.widget.TextView
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.button.MaterialButton
import com.google.android.material.textfield.TextInputEditText

/**
 * 特殊按键编辑页：整张表就是 [Prefs.specialKeys] 里那段 JSON，改一次落盘一次。
 *
 * 终端页在 onResume 里重跑 rebuildKeyRows，两边只共用偏好、没有回调通道，
 * 所以这里不需要通知谁——回到终端就生效。行数不固定，顺序＝列表顺序，
 * 每 7 颗换行的规则由终端那边管，这里只画一颗键一行。
 */
class SpecialKeysActivity : AppCompatActivity() {

    private lateinit var prefs: Prefs
    private val keys = mutableListOf<SpecialKey>()
    private lateinit var list: RecyclerView
    private lateinit var adapter: KeyAdapter

    override fun onCreate(savedInstanceState: Bundle?) {
        prefs = Prefs(this)
        applyTheme()
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_special_keys)

        findViewById<MaterialToolbar>(R.id.toolbar).apply {
            setNavigationOnClickListener { finish() }
            padTopForStatusBars()
            // 写法参考不塞进弹窗：四十多行映射表放对话框里既滚不动也读不完
            setOnMenuItemClickListener { item ->
                if (item.itemId == R.id.action_keymap_help) {
                    startActivity(SpecialKeysHelpActivity.intent(this@SpecialKeysActivity)); true
                } else {
                    false
                }
            }
        }
        window.setLightStatusBar(lightStatusBarFor(prefs.theme, resources.configuration.uiMode))

        keys.addAll(SpecialKeys.decode(prefs.specialKeys))
        list = findViewById(R.id.key_list)
        list.layoutManager = LinearLayoutManager(this)
        adapter = KeyAdapter()
        list.adapter = adapter

        findViewById<View>(R.id.key_editor_footer).padBottomForBars()
        findViewById<MaterialButton>(R.id.btn_add_key).setOnClickListener { showEditor(null, -1) }
        findViewById<MaterialButton>(R.id.btn_reset_keys).setOnClickListener { confirmReset() }
    }

    private fun applyTheme() {
        when (prefs.theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal)
            else -> setTheme(R.style.Theme_AboxTerminal_DayNight)
        }
    }

    companion object {
        fun intent(ctx: android.content.Context) = Intent(ctx, SpecialKeysActivity::class.java)
    }

    /** 一次改动一次落盘，不攒着等返回键——中途被系统回收也不会丢改动。 */
    private fun persist() {
        prefs.specialKeys = SpecialKeys.encode(keys)
    }

    private fun move(from: Int, to: Int) {
        if (from !in keys.indices || to !in keys.indices) return
        keys.add(to, keys.removeAt(from))
        persist()
        adapter.notifyItemMoved(from, to)
        // 上下移能不能点跟位置有关（第一颗没有上移），动过的这两行连着重画
        refreshFrom(minOf(from, to))
    }

    private fun removeAt(pos: Int) {
        // 至少留一颗：全删光以后 decode 会把出厂表请回来，反倒像删不掉
        if (pos !in keys.indices || keys.size <= 1) return
        keys.removeAt(pos)
        persist()
        adapter.notifyItemRemoved(pos)
        // 删掉末位以后，新的末位要重新画（下移该变灰），所以从 pos 与末位之间取更靠前的那个
        refreshFrom(pos.coerceAtMost(keys.size - 1))
    }

    private fun refreshFrom(start: Int) {
        if (start >= keys.size) return
        adapter.notifyItemRangeChanged(start, (2).coerceAtMost(keys.size - start))
    }

    private fun confirmReset() {
        AlertDialog.Builder(this)
            .setMessage(getString(R.string.special_keys_reset_confirm, SpecialKeys.DEFAULT.size))
            .setPositiveButton(R.string.special_keys_reset_ok) { _, _ ->
                keys.clear()
                keys.addAll(SpecialKeys.DEFAULT)
                persist()
                adapter.notifyDataSetChanged()
            }
            .setNegativeButton(R.string.cancel, null)
            .show()
    }

    /** index < 0 ＝新增，否则改第 index 颗。 */
    private fun showEditor(existing: SpecialKey?, index: Int) {
        val view = layoutInflater.inflate(R.layout.dialog_special_key, null as ViewGroup?)
        val etLabel = view.findViewById<TextInputEditText>(R.id.edit_label)
        val etPayload = view.findViewById<TextInputEditText>(R.id.edit_payload)
        val etLong = view.findViewById<TextInputEditText>(R.id.edit_long)
        val error = view.findViewById<TextView>(R.id.key_error)
        if (existing != null) {
            etLabel.setText(existing.label)
            etPayload.setText(existing.payload)
            etLong.setText(existing.longPayload)
        }
        val dialog = AlertDialog.Builder(this)
            .setTitle(if (existing == null) R.string.key_add_title else R.string.key_edit_title)
            .setView(view)
            .setNegativeButton(R.string.cancel, null)
            .setPositiveButton(R.string.key_save, null)
            .show()
        // 默认实现点确定就关窗，校验不过得把窗留着让人改，所以换成自己的监听
        dialog.getButton(DialogInterface.BUTTON_POSITIVE).setOnClickListener {
            val label = etLabel.text?.toString() ?: ""
            val payload = etPayload.text?.toString() ?: ""
            val bad = validate(label, payload)
            if (bad != null) {
                error.text = bad
                error.visibility = View.VISIBLE
                return@setOnClickListener
            }
            val next = SpecialKey(label.trim(), payload, etLong.text?.toString() ?: "")
            if (index in keys.indices) {
                keys[index] = next
                adapter.notifyItemChanged(index)
            } else {
                val at = keys.size
                keys.add(next)
                adapter.notifyItemInserted(at)
                // 原来那颗末位现在能下移了，顺手重画它
                if (at > 0) adapter.notifyItemChanged(at - 1)
                list.smoothScrollToPosition(at)
            }
            persist()
            dialog.dismiss()
        }
    }

    /** 通过返回 null，否则返回要显示的错话。 */
    private fun validate(label: String, payload: String): String? = when {
        label.isBlank() -> getString(R.string.key_err_label)
        payload.isEmpty() -> getString(R.string.key_err_payload)
        // 认不出的 @名字会退化成字面文本发出 @foo，用户只会以为按键坏了，当场拦下
        SpecialKeys.looksLikeName(payload) &&
            payload !in SpecialKeys.STICKY &&
            !SpecialKeys.FUNCTIONS.containsKey(payload) ->
            getString(R.string.key_err_unknown_at, payload)
        else -> null
    }

    /**
     * 行内的 payload 摘要：粘键和功能键就是 @ctrl、@up 这样的原文，
     * 文本类显示用户写的转义原文——存的是什么就显示什么，只在有长按值时补一段。
     */
    private fun payloadSummary(k: SpecialKey): String {
        if (k.longPayload.isEmpty()) return k.payload
        return getString(R.string.key_summary_with_long, k.payload, k.longPayload)
    }

    private fun enable(v: View, on: Boolean) {
        v.isClickable = on
        v.alpha = if (on) 1f else 0.35f
    }

    inner class KeyAdapter : RecyclerView.Adapter<KeyHolder>() {
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): KeyHolder =
            KeyHolder(
                LayoutInflater.from(parent.context)
                    .inflate(R.layout.item_special_key, parent, false)
            )

        override fun getItemCount(): Int = keys.size

        override fun onBindViewHolder(holder: KeyHolder, position: Int) =
            holder.bind(keys[position], position)
    }

    inner class KeyHolder(view: View) : RecyclerView.ViewHolder(view) {
        private val indexText: TextView = view.findViewById(R.id.key_index)
        private val nameText: TextView = view.findViewById(R.id.key_name)
        private val payloadText: TextView = view.findViewById(R.id.key_payload)
        private val up: TextView = view.findViewById(R.id.act_up)
        private val down: TextView = view.findViewById(R.id.act_down)
        private val edit: TextView = view.findViewById(R.id.act_edit)
        private val delete: TextView = view.findViewById(R.id.act_delete)

        fun bind(k: SpecialKey, pos: Int) {
            indexText.text = (pos + 1).toString()
            nameText.text = k.label
            payloadText.text = payloadSummary(k)
            up.setOnClickListener { move(pos, pos - 1) }
            down.setOnClickListener { move(pos, pos + 1) }
            edit.setOnClickListener { showEditor(k, pos) }
            delete.setOnClickListener { removeAt(pos) }
            // setOnClickListener 会把 isClickable 置回 true，禁用态必须在这之后盖上去
            enable(up, pos > 0)
            enable(down, pos < keys.size - 1)
            enable(delete, keys.size > 1)
        }
    }
}
