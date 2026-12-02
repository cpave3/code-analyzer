package shop.blog

import shop.text.slugify

data class Post(val title: String, val body: String) {
    fun slug(): String = slugify(title)
}
