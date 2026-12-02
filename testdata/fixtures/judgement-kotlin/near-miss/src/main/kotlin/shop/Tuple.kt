package shop

data class Launch(val engram: String, val off: String)

// Both values come from launch.engram: related, not an unrelated tuple
// (extras is internal, so it is not asked about as a thin wrapper).
fun start(launch: Launch, env: List<String>): String {
    val (engram, size) = extras(launch)
    return "$engram@$size${env.size}"
}

internal fun extras(launch: Launch): Pair<String, Int> {
    val engram = launch.engram.trim()
    return Pair(engram, engram.length)
}
