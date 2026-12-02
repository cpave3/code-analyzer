package shop

data class Launch(val engram: String, val off: String)

fun start(launch: Launch, env: List<String>): String {
    val engram = launch.engram.trim()
    val paths = env.joinToString(":")
    return "$engram@$paths"
}
