package shop

import java.math.BigDecimal

// Price is an amount in a currency.
data class Price(val amount: BigDecimal, val currency: String) {
    fun plus(other: Price): Price {
        require(other.currency == currency) { "currency mismatch: ${other.currency}" }
        return Price(amount + other.amount, currency)
    }
}

fun main() {
    val total = Price(BigDecimal.ONE, "EUR").plus(Price(BigDecimal.TEN, "EUR"))
    println(total)
}
