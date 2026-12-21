package com.yiqiu.gycore.abox.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * 帮助正文的轻量 Markdown 渲染。
 *
 * 不引第三方库（离线构建也能编），只覆盖帮助页用到的子集：
 * 标题（#）、加粗（**）、行内代码（`）、代码块（```）、无序/有序列表（- / 1.，支持两级缩进）、
 * 引用（>）与分隔线（---）。列表与代码块里的文字可以整段长按复制。
 */
@Composable
fun Markdown(
    markdown: String,
    modifier: Modifier = Modifier,
    style: TextStyle = MaterialTheme.typography.bodyMedium,
) {
    val blocks = remember(markdown) { parseBlocks(markdown) }
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        blocks.forEach { block ->
            when (block) {
                is MdBlock.Heading -> Text(
                    text = renderInline(block.inline),
                    style = when (block.level) {
                        1 -> MaterialTheme.typography.titleLarge
                        2 -> MaterialTheme.typography.titleMedium
                        else -> MaterialTheme.typography.titleSmall
                    },
                )
                is MdBlock.Para -> Text(renderInline(block.inline), style = style)
                is MdBlock.Bullets -> block.items.forEach { ListItem(it, style) }
                is MdBlock.Code -> CodeBlock(block.text)
                is MdBlock.Quote -> Text(
                    text = renderInline(block.inline),
                    style = style,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(start = 10.dp),
                )
                MdBlock.Rule -> HorizontalDivider(Modifier.padding(vertical = 4.dp))
            }
        }
    }
}

// ---- 块级解析 ----

private sealed class MdBlock {
    data class Heading(val level: Int, val inline: List<MdSpan>) : MdBlock()
    data class Para(val inline: List<MdSpan>) : MdBlock()
    data class Bullets(val items: List<MdItem>) : MdBlock()
    data class Code(val text: String) : MdBlock()
    data class Quote(val inline: List<MdSpan>) : MdBlock()
    object Rule : MdBlock()
}

private data class MdItem(
    val level: Int,
    val ordered: Boolean,
    val number: String?,
    val inline: List<MdSpan>,
)

private val headingRe = Regex("^(#{1,6})\\s+(.*)$")
private val bulletRe = Regex("^(\\s*)([-*+•·])\\s+(.*)$")
private val orderedRe = Regex("^(\\s*)(\\d+)[.、)]\\s+(.*)$")
private val quoteRe = Regex("^>\\s?(.*)$")
private val ruleRe = Regex("^\\s*(---|\\*\\*\\*|___)\\s*$")

private fun parseBlocks(src: String): List<MdBlock> {
    val lines = src.replace("\r\n", "\n").split("\n")
    val blocks = mutableListOf<MdBlock>()
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        when {
            line.isBlank() -> i++
            line.trimStart().startsWith("```") -> {
                val buf = StringBuilder()
                i++
                while (i < lines.size && !lines[i].trimStart().startsWith("```")) {
                    buf.append(lines[i]).append('\n')
                    i++
                }
                if (i < lines.size) i++ // 跳过收尾的 ```
                blocks += MdBlock.Code(buf.toString().trimEnd('\n'))
            }
            headingRe.matches(line) -> {
                val m = headingRe.matchEntire(line)!!
                blocks += MdBlock.Heading(m.groupValues[1].length, parseInline(m.groupValues[2]))
                i++
            }
            ruleRe.matches(line) -> {
                blocks += MdBlock.Rule
                i++
            }
            quoteRe.matches(line) -> {
                val buf = StringBuilder()
                while (i < lines.size && quoteRe.matches(lines[i])) {
                    buf.append(quoteRe.matchEntire(lines[i])!!.groupValues[1]).append('\n')
                    i++
                }
                blocks += MdBlock.Quote(parseInline(buf.toString().trimEnd('\n')))
            }
            isListItem(line) != null -> {
                val items = mutableListOf<MdItem>()
                while (i < lines.size) {
                    val item = isListItem(lines[i]) ?: break
                    items += item
                    i++
                }
                blocks += MdBlock.Bullets(items)
            }
            else -> {
                val buf = StringBuilder()
                while (i < lines.size) {
                    val l = lines[i]
                    if (l.isBlank() || l.trimStart().startsWith("```") || headingRe.matches(l) ||
                        ruleRe.matches(l) || quoteRe.matches(l) || isListItem(l) != null
                    ) break
                    buf.append(l).append('\n')
                    i++
                }
                blocks += MdBlock.Para(parseInline(buf.toString().trimEnd('\n')))
            }
        }
    }
    return blocks
}

private fun isListItem(line: String): MdItem? {
    bulletRe.matchEntire(line)?.let { m ->
        return MdItem(
            level = m.groupValues[1].length / 2,
            ordered = false,
            number = null,
            inline = parseInline(m.groupValues[3]),
        )
    }
    orderedRe.matchEntire(line)?.let { m ->
        return MdItem(
            level = m.groupValues[1].length / 2,
            ordered = true,
            number = m.groupValues[2],
            inline = parseInline(m.groupValues[3]),
        )
    }
    return null
}

// ---- 行内解析 ----

private sealed class MdSpan {
    data class Text(val s: String) : MdSpan()
    data class Bold(val children: List<MdSpan>) : MdSpan()
    data class Italic(val children: List<MdSpan>) : MdSpan()
    data class Code(val s: String) : MdSpan()
    data class Link(val text: String) : MdSpan()
}

private fun parseInline(src: String): List<MdSpan> {
    val out = mutableListOf<MdSpan>()
    val text = StringBuilder()
    var i = 0

    fun flush() {
        if (text.isNotEmpty()) {
            out += MdSpan.Text(text.toString())
            text.clear()
        }
    }

    while (i < src.length) {
        val c = src[i]
        when {
            c == '\\' && i + 1 < src.length -> { text.append(src[i + 1]); i += 2 }
            c == '`' -> {
                val end = src.indexOf('`', i + 1)
                if (end > i) {
                    flush()
                    out += MdSpan.Code(src.substring(i + 1, end))
                    i = end + 1
                } else { text.append(c); i++ }
            }
            c == '[' -> {
                val close = src.indexOf(']', i + 1)
                if (close > i && close + 1 < src.length && src[close + 1] == '(') {
                    val end = src.indexOf(')', close + 2)
                    if (end > close) {
                        flush()
                        out += MdSpan.Link(src.substring(i + 1, close))
                        i = end + 1
                    } else { text.append(c); i++ }
                } else { text.append(c); i++ }
            }
            c == '*' -> {
                val strong = i + 1 < src.length && src[i + 1] == '*'
                val markerLen = if (strong) 2 else 1
                val after = if (i + markerLen < src.length) src[i + markerLen] else ' '
                val end = findClosing(src, i + markerLen, strong)
                // CommonMark 的防误判：开头的 * 后不能是空白，收尾的 * 前不能是空白
                if (end > 0 && !after.isWhitespace() && !src[end - 1].isWhitespace()) {
                    flush()
                    val inner = parseInline(src.substring(i + markerLen, end))
                    out += if (strong) MdSpan.Bold(inner) else MdSpan.Italic(inner)
                    i = end + markerLen
                } else { text.append(c); i++ }
            }
            else -> { text.append(c); i++ }
        }
    }
    flush()
    return out
}

private fun findClosing(src: String, start: Int, strong: Boolean): Int {
    var j = start
    while (j < src.length) {
        if (strong && src.startsWith("**", j)) return j
        if (!strong && src[j] == '*') return j
        j++
    }
    return -1
}

// ---- 渲染 ----

@Composable
private fun renderInline(spans: List<MdSpan>): AnnotatedString {
    val codeColor = MaterialTheme.colorScheme.onSurfaceVariant
    val codeBg = MaterialTheme.colorScheme.surfaceVariant
    val linkColor = MaterialTheme.colorScheme.primary
    return buildAnnotatedString {
        spans.forEach { appendSpan(this, it, codeColor, codeBg, linkColor) }
    }
}

private fun appendSpan(
    builder: AnnotatedString.Builder,
    span: MdSpan,
    codeColor: Color,
    codeBg: Color,
    linkColor: Color,
) {
    when (span) {
        is MdSpan.Text -> builder.append(span.s)
        is MdSpan.Bold -> builder.withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
            span.children.forEach { appendSpan(builder, it, codeColor, codeBg, linkColor) }
        }
        is MdSpan.Italic -> builder.withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
            span.children.forEach { appendSpan(builder, it, codeColor, codeBg, linkColor) }
        }
        is MdSpan.Code -> builder.withStyle(
            SpanStyle(
                fontFamily = FontFamily.Monospace,
                color = codeColor,
                background = codeBg.copy(alpha = 0.5f),
            )
        ) { builder.append(span.s) }
        is MdSpan.Link -> builder.withStyle(
            SpanStyle(color = linkColor, textDecoration = TextDecoration.Underline)
        ) { builder.append(span.text) }
    }
}

@Composable
private fun ListItem(item: MdItem, style: TextStyle) {
    Row(Modifier.padding(start = (item.level * 14).dp)) {
        Text(
            if (item.ordered) "${item.number}. " else "• ",
            style = style,
            modifier = Modifier.padding(end = 6.dp),
        )
        Text(renderInline(item.inline), style = style)
    }
}

@Composable
private fun CodeBlock(code: String) {
    Text(
        text = code,
        fontFamily = FontFamily.Monospace,
        fontSize = 12.sp,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surfaceVariant.copy(alpha = 0.5f))
            .padding(horizontal = 10.dp, vertical = 8.dp),
    )
}
