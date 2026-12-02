package shop.domain

import java.math.BigDecimal
import shop.text.slugify

// discountRate is the share of the subtotal an order saves.
fun discountRate(order: Order): BigDecimal {
    val total = order.subtotal()
    if (order.member && total > BigDecimal(100)) {
        return BigDecimal("0.08")
    }
    if (order.coupon?.let { slugify(it) } == "vip") {
        return BigDecimal("0.10")
    }
    return BigDecimal.ZERO
}
