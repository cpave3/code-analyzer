package shop.blog

private fun slugTag(raw: String, limit: Int = 20): String {
    val lower = raw.trim().lowercase()
    val dashed = lower.replace(Regex("[^a-z0-9]+"), "_")
    val clean = dashed.trim('_')
    if (clean.length > limit) {
        return clean.take(limit).trimEnd('_')
    }
    return clean
}

fun tagSlugs(tags: List<String>): List<String> = tags.map { slugTag(it) }
