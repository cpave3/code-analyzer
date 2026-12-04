package shop.service

import java.time.Instant
import shop.domain.Invoice
import shop.domain.Order

// Slop holds one instance of each Kotlin defect rule.
class Slop(private val log: Logger) {
    fun unusedLocal(order: Order): Int {
        val leftover = order.lines.size
        return order.lines.count()
    }

    fun unreachable(order: Order): Int {
        return order.lines.size
        println("never")
    }

    private fun neverCalled(): Int = 42

    fun swallow(order: Order) {
        try {
            order.subtotal()
        } catch (e: Exception) {
        }
    }

    fun fallback(order: Order): Int? {
        return try {
            order.lines.first().quantity
        } catch (e: NoSuchElementException) {
            null
        }
    }

    fun logged(order: Order): Int {
        var n = 0
        try {
            n = order.lines.first().quantity
        } catch (e: Exception) {
            log.warn("no lines", e)
        }
        return n
    }

    fun later(order: Order): Int = TODO("price the order")

    @Suppress("UNCHECKED_CAST") // the legacy store keeps raw maps
    fun cast(raw: Any): Map<String, Int> = raw as Map<String, Int>

    fun needless(order: Order): String {
        if (order == null) {
            return "none"
        }
        // order lines size
        val lines = order.lines.size
        return order.id + lines
    }

    // for now, every order ships from the default region
    fun region(): String = System.getenv("SHOP_REGION") ?: "eu"
}

internal fun internalUnused(): Int = 7

interface Logger {
    fun warn(message: String, e: Throwable)
}

// ready alternates && and || four levels deep: readability/mixed-condition.
fun ready(paid: Boolean, packed: Boolean, held: Boolean, express: Boolean): Boolean =
    paid && (packed || (express && !held)) || express && held

// rethrown's catch only rethrows: defensive/useless-catch.
fun rethrown(order: Order): Int {
    try {
        return order.lines.first().quantity
    } catch (e: NoSuchElementException) {
        // log.warn("rethrown", e)
        throw e
    }
}

// positive spells out its condition's value: readability/redundant-boolean.
fun positive(n: Int): Boolean = if (n > 0) true else false

// unit's branches are the same: readability/identical-branches.
fun unit(n: Int): String = if (n > 1) "item" else "item"

// doubled names its result only to return it: readability/immediate-return.
fun doubled(n: Int): Int {
    val d = n * 2
    return d
}

// reread logs the exception and rethrows it: lost-errors/log-and-rethrow.
fun reread(order: Order): Int {
    try {
        return order.lines.first().quantity
    } catch (e: NoSuchElementException) {
        println("no lines: $e")
        throw e
    }
}

// Envelope has no members: incomplete/empty-class.
class Envelope
