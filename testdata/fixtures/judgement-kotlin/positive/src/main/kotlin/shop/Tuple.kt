package shop

data class Launch(val engram: String, val off: String)

fun start(launch: Launch, env: List<String>): String {
    val (engram, paths) = extras(launch, env)
    val (off, size) = tail(launch, env)
    return "$engram@$paths$off$size"
}

private fun extras(launch: Launch, env: List<String>): Pair<String, String> {
    val engram = launch.engram.trim()
    val paths = env.joinToString(":")
    return Pair(engram, paths)
}

private fun tail(launch: Launch, env: List<String>) = launch.off.trim() to env.drop(1).joinToString("")
