package shop

interface Shape {
    fun area(): Int
}

class Square(private val side: Int) : Shape {
    override fun area(): Int = side * side
}

private fun pad(s: String, width: Int = 4): String = s.padStart(width)

private fun label(name: String, upper: Boolean): String {
    return if (upper) name.uppercase() else name
}

private fun sum(a: Int, b: Int, c: Int): Int = a + b

fun run(xs: List<Int>): List<String> {
    val out = mutableListOf<String>()
    for (x in xs) {
        out.add(pad(x.toString()) + label("x", false))
    }
    out.add(pad("total") + label("n", false) + sum(1, 2, 3) + Square(2).area())
    return out
}
