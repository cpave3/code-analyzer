package shop

data class Def(val name: String, val off: String, val steps: List<String>)

fun problems(d: Def): List<String> {
    val out = mutableListOf<String>()
    for (check in listOf(::nameProblem, ::offProblem)) {
        if (check(d)) {
            out.add(check.name)
        }
    }
    if (d.steps.isEmpty()) {
        out.add("steps")
    }
    return out
}

fun nameProblem(d: Def): Boolean = d.name == "all"

fun offProblem(d: Def): Boolean = d.off == "?"
