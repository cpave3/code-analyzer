package shop

// Two implementations; every option passed; values differ; every parameter
// read; and the CSV writer is called from code that existed before.
interface Shape {
    fun area(): Int
}

class Square(private val side: Int) : Shape {
    override fun area(): Int = side * side
}

class Circle(private val r: Int) : Shape {
    override fun area(): Int = 3 * r * r
}

private fun pad(s: String, width: Int = 4): String = s.padStart(width)

private fun label(name: String, upper: Boolean): String {
    return if (upper) name.uppercase() else name
}

private fun sum(a: Int, b: Int, c: Int): Int = a + b + c

fun run(xs: List<Int>): List<String> {
    val out = mutableListOf<String>()
    for (x in xs) {
        out.add(pad(x.toString(), 6) + label("x", true))
    }
    out.add(pad("total", 8) + label("n", false) + sum(1, 2, 3) + sum(4, 5, 6) + Square(2).area() + Circle(1).area())
    out.add(writeCsv(listOf(out)))
    return out
}
