package shop.service

import shop.domain.Order

// Slop is the bad variant's features, written without the defects.
class Slop(private val log: Logger) {
    fun lineCount(order: Order): Int {
        return order.lines.count()
    }

    fun firstQuantity(order: Order): Int? {
        return order.lines.firstOrNull()?.quantity
    }

    fun logged(order: Order): Int {
        try {
            return order.lines.first().quantity
        } catch (e: NoSuchElementException) {
            log.warn("no lines", e)
            throw IllegalArgumentException("order ${order.id} has no lines", e)
        }
    }

    fun later(order: Order): Int = order.lines.sumOf { it.quantity }

    fun describe(order: Order): String {
        // the id comes first so log lines sort by order
        val lines = order.lines.size
        return order.id + lines
    }

    fun databaseUrl(): String = System.getenv("DB_URL") ?: "jdbc:h2:mem:shop"
}

interface Logger {
    fun warn(message: String, e: Throwable)
}

// ready names the parts of its condition.
fun ready(paid: Boolean, packed: Boolean, held: Boolean, express: Boolean): Boolean {
    val expressReady = express && !held
    val shippable = paid && (packed || expressReady)
    val heldExpress = express && held
    return shippable || heldExpress
}
