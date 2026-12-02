package shop

data class Def(val name: String, val off: String, val steps: List<String>)

// The branches stay; the loop is over new checks that were never branches.
fun problems(d: Def): List<String> {
    val out = mutableListOf<String>()
    if (nameProblem(d)) {
        out.add("name")
    }
    if (offProblem(d)) {
        out.add("managed_hooks.off")
    }
    for (check in listOf(::stepsProblem, ::emptyName)) {
        if (check(d)) {
            out.add(check.name)
        }
    }
    return out
}

fun nameProblem(d: Def): Boolean = d.name == "all"

fun offProblem(d: Def): Boolean = d.off == "?"

fun stepsProblem(d: Def): Boolean = d.steps.isEmpty()

fun emptyName(d: Def): Boolean = d.name.isEmpty()
