package shop

// trimmed has two callers; key is not private: neither is a thin wrapper.
fun resume(rows: Map<String, String>, id: String): String {
    return rows[trimmed(id)] ?: rows[trimmed(id.lowercase())] ?: "none"
}

private fun trimmed(id: String): String = id.trim()

class Store(private val rows: Map<String, String>) {
    fun latest(id: String): String {
        return rows[key(id)] ?: "none"
    }

    fun key(id: String): String {
        return id.trim().lowercase()
    }
}
