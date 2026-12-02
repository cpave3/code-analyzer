package shop

fun writeCsv(rows: List<List<String>>): String {
    val out = StringBuilder()
    for (row in rows) {
        out.appendLine(csvRow(row))
    }
    return out.toString()
}

fun csvRow(cells: List<String>): String {
    return cells.joinToString(",") { it.replace("\"", "\"\"") }
}

// A class with a supertype may be created by a framework by name: an entry
// point, not an island.
class AuditJob : Runnable {
    override fun run() {
        println(describe())
    }

    fun describe(): String = "audit"
}
