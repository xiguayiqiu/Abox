package com.yiqiu.gycore.abox.terminal

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.widget.LinearLayout
import android.widget.TextView
import androidx.appcompat.app.AppCompatActivity
import com.google.android.material.appbar.MaterialToolbar
import com.google.android.material.card.MaterialCardView

/**
 * 键盘映射参考页：从特殊按键编辑页右上角的帮助按钮进来。
 *
 * 表在 [Keymap] 里，两端共用一份——转义序列不是文案，不该各翻一遍；这里只把每节画成一张卡：
 * 键面靠左、写法靠右（等宽），节下最多一句注释。行是代码生成的，因为节数和行数是数据决定的。
 */
class SpecialKeysHelpActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        val prefs = Prefs(this)
        applyTheme(prefs.theme)
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_special_keys_help)

        findViewById<MaterialToolbar>(R.id.toolbar).apply {
            setNavigationOnClickListener { finish() }
            padTopForStatusBars()
        }
        findViewById<View>(R.id.keymap_scroll).padBottomForBars()
        window.setLightStatusBar(lightStatusBarFor(prefs.theme, resources.configuration.uiMode))

        val body = findViewById<LinearLayout>(R.id.keymap_body)
        body.addView(
            note(this, getString(R.string.keymap_intro)),
            LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { bottomMargin = dp(this@SpecialKeysHelpActivity, 12) },
        )
        for (section in Keymap.SECTIONS) {
            body.addView(card(this, section.id, section.rows))
        }
    }

    private fun applyTheme(theme: String) {
        when (theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal)
            else -> setTheme(R.style.Theme_AboxTerminal_DayNight)
        }
    }

    companion object {
        fun intent(ctx: Context) = Intent(ctx, SpecialKeysHelpActivity::class.java)

        private fun dp(ctx: Context, v: Int): Int =
            (v * ctx.resources.displayMetrics.density).toInt()

        private fun note(ctx: Context, text: String): TextView = TextView(ctx).apply {
            this.text = text
            setTextAppearance(R.style.KeymapNote)
        }

        /** 一节一张卡：标题、每行「键面 + 写法」、最多一句注释。 */
        private fun card(ctx: Context, id: String, rows: List<KeymapRow>): MaterialCardView {
            val card = MaterialCardView(ctx).apply {
                layoutParams = LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT,
                ).apply { bottomMargin = dp(ctx, 12) }
                radius = dp(ctx, 12).toFloat()
            }
            val col = LinearLayout(ctx).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(ctx, 16), dp(ctx, 12), dp(ctx, 16), dp(ctx, 12))
            }
            col.addView(TextView(ctx).apply {
                text = ctx.getString(sectionTitle(id))
                setTextAppearance(R.style.KeymapSectionTitle)
            })
            for (r in rows) {
                val row = LinearLayout(ctx).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    setPadding(0, dp(ctx, 5), 0, dp(ctx, 5))
                }
                row.addView(TextView(ctx).apply {
                    text = r.key
                    setTextAppearance(R.style.KeymapKey)
                    layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
                        .apply { marginEnd = dp(ctx, 12) }
                })
                row.addView(TextView(ctx).apply {
                    text = r.code
                    setTextAppearance(R.style.KeymapCode)
                })
                col.addView(row)
            }
            val noteRes = sectionNote(id)
            if (noteRes != 0) col.addView(note(ctx, ctx.getString(noteRes)))
            card.addView(col)
            return card
        }

        private fun sectionTitle(id: String): Int = when (id) {
            "sticky" -> R.string.keymap_sec_sticky
            "named" -> R.string.keymap_sec_named
            "ctrl_letters" -> R.string.keymap_sec_ctrl_letters
            "ctrl_symbols" -> R.string.keymap_sec_ctrl_symbols
            "alt" -> R.string.keymap_sec_alt
            "function_keys" -> R.string.keymap_sec_function
            "editing" -> R.string.keymap_sec_editing
            "arrows" -> R.string.keymap_sec_arrows
            "numpad" -> R.string.keymap_sec_numpad
            "silent" -> R.string.keymap_sec_silent
            else -> R.string.keymap_sec_escape
        }

        private fun sectionNote(id: String): Int = when (id) {
            "sticky" -> R.string.keymap_note_sticky
            "named" -> R.string.keymap_note_named
            "ctrl_letters" -> R.string.keymap_note_ctrl_letters
            "ctrl_symbols" -> R.string.keymap_note_ctrl_symbols
            "alt" -> R.string.keymap_note_alt
            "function_keys" -> R.string.keymap_note_function
            "editing" -> R.string.keymap_note_editing
            "arrows" -> R.string.keymap_note_arrows
            "numpad" -> R.string.keymap_note_numpad
            "silent" -> R.string.keymap_note_silent
            else -> R.string.keymap_note_escape
        }
    }
}
