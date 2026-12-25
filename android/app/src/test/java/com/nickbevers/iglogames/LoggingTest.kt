package com.nickbevers.iglogames

import java.io.File
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LoggingTest {
    @Test fun tokenStaysOutOfLogs() {
        val sources = File("src/main/java").walkTopDown().filter { it.extension in setOf("kt", "java") }.toList()
        assertTrue(sources.isNotEmpty())
        val call = Regex("""\b(?:Log\s*\.\s*\w+|println|printStackTrace|System\s*\.\s*(?:out|err)\s*\.\s*\w+)\s*\(""")
        val sensitive = Regex("token|authorization|bearer", RegexOption.IGNORE_CASE)
        val header = Regex("""\bauthorizationHeader\s*\(\s*\)""")
        val declaration = Regex("""\bfun\s+authorizationHeader\s*\(\s*\)""")
        for (file in sources) {
            val source = file.readText()
            if (file.name != "GamesClient.kt") {
                assertFalse(file.path, header.containsMatchIn(source.replace(declaration, "")))
            }
            for (match in call.findAll(source)) {
                val start = source.lastIndexOf('\n', match.range.first) + 1
                var end = match.range.last + 1
                var depth = 1
                while (depth > 0 && end < source.length) {
                    when (source[end++]) {
                        '(' -> depth++
                        ')' -> depth--
                    }
                }
                assertFalse(file.path, sensitive.containsMatchIn(source.substring(start, end)))
            }
        }
    }
}
