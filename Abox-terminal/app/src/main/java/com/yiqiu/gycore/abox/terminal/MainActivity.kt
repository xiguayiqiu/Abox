package com.yiqiu.gycore.abox.terminal

import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.TextView
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.google.android.material.appbar.MaterialToolbar
import org.json.JSONArray

data class AboxInstance(val name: String, val state: String, val image: String, val net: String)

class MainActivity : AppCompatActivity() {

    private val main = Handler(Looper.getMainLooper())
    private val items = mutableListOf<AboxInstance>()
    private lateinit var adapter: InstanceAdapter
    private lateinit var subtitle: TextView
    private lateinit var emptyState: View
    private lateinit var emptyTitle: TextView
    private lateinit var emptyDesc: TextView
    private lateinit var list: RecyclerView
    private var loading = false
    // 本页创建时用的主题；从设置页返回发现变了就整页重建换肤
    private var appliedTheme = ""

    override fun onCreate(savedInstanceState: Bundle?) {
        applyTheme()
        appliedTheme = Prefs(this).theme
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        subtitle = findViewById(R.id.subtitle)
        emptyState = findViewById(R.id.empty_state)
        emptyTitle = findViewById(R.id.empty_title)
        emptyDesc = findViewById(R.id.empty_desc)
        list = findViewById(R.id.instance_list)
        list.layoutManager = LinearLayoutManager(this)
        adapter = InstanceAdapter()
        list.adapter = adapter
        findViewById<MaterialToolbar>(R.id.toolbar).padTopForStatusBars()
        list.padBottomForBars()
        window.setLightStatusBar(lightStatusBarFor(appliedTheme, resources.configuration.uiMode))

        findViewById<MaterialToolbar>(R.id.toolbar).setOnMenuItemClickListener { item ->
            when (item.itemId) {
                R.id.action_refresh -> { refresh(); true }
                R.id.action_settings -> { startActivity(SettingsActivity.intent(this)); true }
                else -> false
            }
        }
        findViewById<View>(R.id.retry_btn).setOnClickListener {
            AboxEnv.resetCaches()
            refresh()
        }

        refresh()
    }

    private fun applyTheme() {
        when (Prefs(this).theme) {
            "light" -> setTheme(R.style.Theme_AboxTerminal_Light)
            "dark" -> setTheme(R.style.Theme_AboxTerminal)
            else -> setTheme(R.style.Theme_AboxTerminal_DayNight)
        }
    }

    override fun onResume() {
        super.onResume()
        if (Prefs(this).theme != appliedTheme) recreate()
    }

    private fun refresh() {
        if (loading) return
        loading = true
        showEmpty(R.string.empty_probing_t, R.string.probing, retry = false)
        Thread {
            val json = AboxEnv.instancesJson()
            val parsed = json?.let { runCatching { parseInstances(it) }.getOrNull() }
            main.post {
                loading = false
                when {
                    AboxEnv.resolveSu() == null ->
                        showEmpty(R.string.empty_no_root_t, R.string.no_root, retry = true)
                    parsed == null ->
                        showEmpty(R.string.empty_no_abox_t, R.string.no_abox, retry = true)
                    parsed.isEmpty() ->
                        showEmpty(R.string.empty_none_t, R.string.no_instances, retry = true)
                    else -> {
                        emptyState.visibility = View.GONE
                        list.visibility = View.VISIBLE
                        subtitle.text = resources.getQuantityString(
                            R.plurals.list_subtitle, parsed.size, parsed.size
                        )
                        items.clear()
                        items.addAll(parsed)
                        adapter.notifyDataSetChanged()
                    }
                }
            }
        }.start()
    }

    private fun showEmpty(titleRes: Int, descRes: Int, retry: Boolean) {
        items.clear()
        adapter.notifyDataSetChanged()
        list.visibility = View.GONE
        subtitle.text = ""
        emptyState.visibility = View.VISIBLE
        emptyTitle.setText(titleRes)
        emptyDesc.setText(descRes)
        findViewById<View>(R.id.retry_btn).visibility = if (retry) View.VISIBLE else View.GONE
    }

    private fun parseInstances(json: String): List<AboxInstance> {
        val arr = JSONArray(json)
        val out = ArrayList<AboxInstance>(arr.length())
        for (i in 0 until arr.length()) {
            val o = arr.getJSONObject(i)
            out.add(
                AboxInstance(
                    o.optString("name"),
                    o.optString("state"),
                    o.optString("image"),
                    o.optString("net"),
                )
            )
        }
        return out
    }

    private fun openTerminal(inst: AboxInstance, session: Int) {
        startActivity(
            Intent(this, TerminalActivity::class.java)
                .putExtra(TerminalActivity.EXTRA_NAME, inst.name)
                .putExtra(TerminalActivity.EXTRA_SESSION, session)
        )
    }

    private fun askSession(inst: AboxInstance) {
        val input = EditText(this).apply {
            inputType = android.text.InputType.TYPE_CLASS_NUMBER
            setText("1")
        }
        AlertDialog.Builder(this)
            .setTitle(getString(R.string.session_for, inst.name))
            .setMessage(R.string.session_hint)
            .setView(input)
            .setPositiveButton(R.string.connect) { _, _ ->
                openTerminal(inst, input.text.toString().toIntOrNull() ?: 0)
            }
            .setNegativeButton(R.string.cancel, null)
            .show()
    }

    inner class InstanceAdapter : RecyclerView.Adapter<InstanceHolder>() {
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): InstanceHolder =
            InstanceHolder(LayoutInflater.from(parent.context).inflate(R.layout.item_instance, parent, false))

        override fun getItemCount(): Int = items.size

        override fun onBindViewHolder(holder: InstanceHolder, position: Int) {
            holder.bind(items[position])
        }
    }

    inner class InstanceHolder(view: View) : RecyclerView.ViewHolder(view) {
        private val name: TextView = view.findViewById(R.id.inst_name)
        private val state: TextView = view.findViewById(R.id.inst_state)
        private val meta: TextView = view.findViewById(R.id.inst_meta)

        fun bind(inst: AboxInstance) {
            name.text = inst.name
            state.text = stateLabel(inst.state)
            state.setBackgroundResource(
                when (inst.state) {
                    "running" -> R.drawable.chip_running
                    "error" -> R.drawable.chip_error
                    else -> R.drawable.chip_stopped
                }
            )
            state.setTextColor(
                when (inst.state) {
                    "running" -> androidx.core.content.ContextCompat.getColor(itemView.context, R.color.chip_running_fg)
                    "error" -> androidx.core.content.ContextCompat.getColor(itemView.context, R.color.chip_error_fg)
                    else -> androidx.core.content.ContextCompat.getColor(itemView.context, R.color.chip_stopped_fg)
                }
            )
            val parts = listOfNotNull(
                inst.image.ifBlank { null },
                netLabel(inst.net).takeIf { it != "-" },
            )
            meta.text = parts.joinToString(" · ")
            val running = inst.state == "running"
            itemView.isClickable = running
            itemView.alpha = if (running) 1f else 0.55f
            itemView.setOnClickListener { if (running) openTerminal(inst, 0) }
            itemView.setOnLongClickListener {
                if (running) askSession(inst)
                running
            }
        }

        private fun stateLabel(s: String) = when (s) {
            "running" -> itemView.context.getString(R.string.state_running)
            "stale" -> itemView.context.getString(R.string.state_stale)
            "error" -> itemView.context.getString(R.string.state_error)
            "stopped" -> itemView.context.getString(R.string.state_stopped)
            else -> s
        }

        private fun netLabel(net: String) = when (net) {
            "shared" -> itemView.context.getString(R.string.net_shared)
            "none" -> itemView.context.getString(R.string.net_loopback)
            else -> "-"
        }
    }
}
