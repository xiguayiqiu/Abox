package com.yiqiu.gycore.abox.terminal

import android.content.Intent
import android.os.Bundle
import androidx.appcompat.app.AppCompatActivity

/** abox-terminal://session?name=<别名>&session=<会话号>，供 Abox / adb 直达。 */
class SessionShortcutActivity : AppCompatActivity() {

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val name = intent?.data?.getQueryParameter("name").orEmpty()
        val session = intent?.data?.getQueryParameter("session")?.toIntOrNull() ?: 0
        if (name.isNotEmpty()) {
            startActivity(
                Intent(this, TerminalActivity::class.java)
                    .putExtra(TerminalActivity.EXTRA_NAME, name)
                    .putExtra(TerminalActivity.EXTRA_SESSION, session)
            )
        } else {
            startActivity(Intent(this, MainActivity::class.java))
        }
        finish()
    }
}
