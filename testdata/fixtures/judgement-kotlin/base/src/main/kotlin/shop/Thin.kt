package shop

fun resume(rows: Map<String, String>, id: String): String {
    return rows[id.trim()] ?: "none"
}

class Store(private val rows: Map<String, String>) {
    fun latest(id: String): String {
        return rows[id.trim().lowercase()] ?: "none"
    }
}
