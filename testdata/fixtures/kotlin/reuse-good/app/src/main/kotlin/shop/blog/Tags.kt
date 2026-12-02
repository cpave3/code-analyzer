package shop.blog

import shop.text.slugify

fun tagSlugs(tags: List<String>): List<String> = tags.map { slugify(it, 20) }
