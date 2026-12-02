package shop

fun run(xs: List<Int>): List<String> {
    val out = mutableListOf<String>()
    for (x in xs) {
        out.add(x.toString())
    }
    return out
}
