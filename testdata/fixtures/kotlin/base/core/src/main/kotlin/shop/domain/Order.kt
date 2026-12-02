package shop.domain

import java.math.BigDecimal

data class OrderLine(val sku: String, val quantity: Int, val unitPrice: BigDecimal)

data class Order(val id: String, val lines: List<OrderLine>, val member: Boolean, val coupon: String?) {
    fun subtotal(): BigDecimal {
        return lines.fold(BigDecimal.ZERO) { acc, line -> acc + line.unitPrice * BigDecimal(line.quantity) }
    }
}
