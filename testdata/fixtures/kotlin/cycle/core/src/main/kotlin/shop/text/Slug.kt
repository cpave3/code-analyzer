package shop.text

import shop.domain.Order

fun slugify(input: String, maxLength: Int = 40): String {
    val lowered = input.trim().lowercase()
    val replaced = lowered.replace(Regex("[^a-z0-9]+"), "-")
    val trimmed = replaced.trim('-')
    if (trimmed.length > maxLength) {
        return trimmed.take(maxLength).trimEnd('-')
    }
    return trimmed
}

fun orderSlug(order: Order): String = slugify(order.id)
