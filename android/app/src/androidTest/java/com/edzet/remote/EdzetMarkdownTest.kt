package com.edzet.remote

import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

// No Activity, network, vault or Android services required. The Android test source
// set provides the platform org.json implementation instead of the JVM stub.
class EdzetMarkdownTest {
    private fun parse(body: String, layout: String = """{"dialect":2}""") =
        parseEdzetMarkdown(body.trimIndent(), layout)

    private fun JSONObject.child(i: Int) = getJSONArray("children").getJSONObject(i)
    private fun JSONObject.block(i: Int) = getJSONArray("blocks").getJSONObject(i)
    private fun JSONObject.root(i: Int) = getJSONArray("structure").getJSONObject(i)
    private fun JSONObject.runAt(i: Int) = getJSONArray("runs").getJSONObject(i)
    private fun JSONObject.text(): String {
        val runs = getJSONArray("runs")
        return (0 until runs.length()).joinToString("") { runs.getJSONObject(it).getString("text") }
    }
    private fun JSONObject.cell(row: Int, col: Int) = getJSONArray("rows").getJSONArray(row).getJSONObject(col)

    @Test fun richDelimitersRequireClosingBracesAndRespectEscapes() {
        val doc = parse("""
            :::section{dir=rtl}
            {checked} \{checked\} {checked
            :::
        """)
        assertEquals("section", doc.root(0).getString("kind"))
        assertEquals("rtl", doc.block(0).getString("dir"))
        assertEquals("☑ {checked} {checked", doc.block(0).text())
    }

    @Test fun classicIsDefaultAndRichSyntaxIsLiteral() {
        val doc = parse("# Title {#id}\r\n\r\n{align=end}\r\n[Hi]{bold=true} {br}\r\n\r\n    code\r\n\r\n:::pagebreak", "bad layout")
        assertTrue(doc.getBoolean("ok"))
        assertEquals("document", doc.getString("format"))
        assertEquals(1, doc.getInt("dialect"))
        assertEquals("Title {#id}", doc.block(0).text())
        assertEquals("{align=end}\n[Hi]{bold=true} {br}", doc.block(1).text())
        assertEquals("code", doc.block(2).getString("kind"))
        assertEquals(":::pagebreak", doc.block(3).text())
    }

    @Test fun headingsInlineFormattingAndForwardReferences() {
        val doc = parse("""
            Main
            ====

            **bold *and italic*** ~~gone~~ ==mark== ``a`b`` \*escape\*
            [label][site] ![icon](assets/a(b).png)

            [SITE]: <https://example.org> "Title"
        """, "{}")
        assertEquals(1, doc.block(0).getInt("level"))
        val p = doc.block(1)
        assertEquals("bold and italic gone mark a`b *escape*\nlabel icon", p.text())
        assertTrue(p.runAt(1).getBoolean("bold"))
        assertTrue(p.runAt(1).getBoolean("italic"))
        assertTrue(p.runAt(3).getBoolean("strike"))
        assertTrue(p.runAt(5).getBoolean("highlight"))
        assertTrue(p.runAt(7).getBoolean("code"))
        assertEquals("https://example.org", p.runAt(10).getString("href"))
        assertEquals("assets/a(b).png", p.runAt(12).getString("src"))
    }

    @Test fun namedStylesDirectionAndBreaks() {
        val doc = parse("""
            :::section{dir=rtl}
            {align=center}
            ## Title {#intro .Lead}
            [span]{.Accent dir=ltr}
            :::pagebreak
            :::colbreak
            ```kt
            :::pagebreak
            ```
            :::

            123 ހެޔޮ
        """, """{"dialect":2,"styles":{"Lead":{"bold":true},"Accent":{"basedOn":"Lead","italic":true}}}""")
        assertEquals("section", doc.root(0).getString("kind"))
        assertEquals("intro", doc.block(0).getString("id"))
        assertEquals("center", doc.block(0).getString("align"))
        assertEquals("rtl", doc.block(0).getString("dir"))
        val span = doc.block(1).runAt(0)
        assertTrue(span.getBoolean("italic") && span.getBoolean("bold"))
        assertEquals("ltr", span.getString("dir"))
        assertTrue(doc.block(2).getBoolean("pageBreak"))
        assertEquals("columnBreak", doc.root(0).child(3).getString("kind"))
        assertEquals(":::pagebreak", doc.block(4).text())
        assertEquals("ltr", doc.block(4).getString("dir"))
        assertTrue(doc.block(5).getBoolean("rtl"))
    }

    @Test fun nestedListsQuotesAndContinuation() {
        val doc = parse("""
            {list="thaana,lower-roman" marker="%1.,(%2)"}
            1. ހެޔޮ
               1. nested
            2. second

            > - [x] task
            > - [ ] pending

            {continue=true}
            1. next
        """)
        assertEquals("ހ.", doc.root(0).child(0).getString("number"))
        assertEquals("(i)", doc.root(0).child(0).child(1).child(0).getString("number"))
        assertEquals(2, doc.block(1).getInt("listLevel"))
        assertEquals("quote", doc.block(3).getString("kind"))
        assertTrue(doc.block(3).text().startsWith("☑"))
        assertFalse(doc.root(1).child(0).child(1).getBoolean("checked"))
        assertEquals("3.  next", doc.block(5).text())
    }

    @Test fun pipeTablesRetainMergedCellsAttributesAndEscapes() {
        val doc = parse("""
            :::table{headerRows=2}
            | A | < | C |
            |:-|:-:|-:|
            | ^ | ^ | {align=end} 3 |
            | a\|b | {{amount | number:2}} | **c** |
            :::

            A | B
            - | -
            ^ | <
        """)
        val t = doc.block(0)
        assertEquals(2, t.cell(0, 0).getInt("rowSpan"))
        assertEquals(2, t.cell(0, 0).getInt("colSpan"))
        assertTrue(t.cell(1, 1).getBoolean("covered"))
        assertTrue(t.cell(1, 2).getBoolean("bold"))
        assertEquals("end", t.cell(1, 2).getString("align"))
        assertEquals("a|b", t.cell(2, 0).getString("text"))
        assertEquals("{{amount}}", t.cell(2, 1).getString("text"))
        assertTrue(t.cell(2, 2).runAt(0).getBoolean("bold"))
        assertEquals("<", doc.block(1).cell(1, 1).getString("text"))
    }

    @Test fun blockTablesKeepParagraphsAndRowSpans() {
        val doc = parse("""
            :::table{dir=rtl}
            :::row{header=true}
            :::cell{rowspan=2}
            First

            Second
            :::
            :::cell
            next
            :::
            :::
            :::row
            :::cell
            last
            :::
            :::
            :::
        """)
        assertEquals("Second", doc.root(0).child(0).child(0).child(1).text())
        assertEquals("First\nSecond", doc.block(0).cell(0, 0).getString("text"))
        assertEquals("last", doc.block(0).cell(1, 1).getString("text"))
        assertTrue(doc.block(0).cell(1, 1).getBoolean("rtl"))
    }

    @Test fun imagesNotesMathAndControlsStayLocal() {
        val doc = parse("""
            See [](#fig) and [^n] or [^missing].

            ![Chart](assets/plot.png "Growth"){#fig width=60% caption="{n}: Growth"}

            {check}{checked}{br}{tab}{select:"Yes|No"}{blank:2cm}

            $$
            x^2
            $$

            [^n]: {note=end} **Source**
        """, """{"dialect":2,"notes":{"endnoteFormat":"lower-roman"}}""")
        assertEquals("See Figure 1 and [i] or [^missing].", doc.block(0).text())
        assertEquals("image", doc.block(1).getString("kind"))
        assertEquals("assets/plot.png", doc.block(1).getString("src"))
        assertEquals("Figure 1: Growth", doc.block(1).getString("caption"))
        assertEquals("☐☑\n\tYes______", doc.block(2).text())
        assertEquals("math", doc.block(3).getString("kind"))
        assertEquals("i", doc.getJSONObject("footnotes").getJSONObject("n").getString("label"))
    }

    @Test fun largePreviewReportsTruncationAndKeepsTheTree() {
        val doc = parse("# Heading\n".repeat(1100))
        assertTrue(doc.getBoolean("truncated"))
        assertEquals(1024, doc.getJSONArray("blocks").length())
        assertEquals(1100, doc.getJSONArray("structure").length())
    }

    @Test fun malformedInputPreservesTextAndBoundsNesting() {
        val doc = parse(":::unknown\n{bold=true}\n\n" + "> ".repeat(1000) + "body\n:::\n\n" + "[".repeat(5000))
        assertEquals("unknown", doc.root(0).getString("kind"))
        assertEquals("{bold=true}", doc.block(0).text())
        assertTrue(doc.block(1).text().endsWith("body"))
        assertEquals(5000, doc.block(2).text().length)
    }
}
