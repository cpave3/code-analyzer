package shop

fun resume(rows: Map<String, String>, id: String): String {
    return rows[trimmed(id)] ?: "none"
}

private fun trimmed(id: String): String = id.trim()

class Store(private val rows: Map<String, String>) {
    fun latest(id: String): String {
        return rows[key(id)] ?: "none"
    }

    private fun key(id: String): String {
        return id.trim().lowercase()
    }
}
