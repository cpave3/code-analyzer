package shop

data class Def(val name: String, val off: String, val steps: List<String>)

fun problems(d: Def): List<String> {
    val out = mutableListOf<String>()
    if (nameProblem(d)) {
        out.add("name")
    }
    if (offProblem(d)) {
        out.add("managed_hooks.off")
    }
    if (d.steps.isEmpty()) {
        out.add("steps")
    }
    return out
}

fun nameProblem(d: Def): Boolean = d.name == "all"

fun offProblem(d: Def): Boolean = d.off == "?"
