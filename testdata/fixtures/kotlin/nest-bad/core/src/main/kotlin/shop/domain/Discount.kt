package shop.domain

import java.math.BigDecimal

// discountRate is the share of the subtotal an order saves.
fun discountRate(order: Order): BigDecimal {
    val total = order.subtotal()
    var rate = BigDecimal.ZERO
    if (order.member) {
        rate = BigDecimal("0.05")
        if (total > BigDecimal(100)) {
            if (order.coupon != null) {
                if (order.coupon == "VIP" || order.coupon == "GOLD") {
                    rate = BigDecimal("0.20")
                } else {
                    rate = BigDecimal("0.10")
                }
            } else {
                rate = BigDecimal("0.08")
            }
        }
    } else if (order.coupon != null && total > BigDecimal(50)) {
        rate = if (order.coupon == "VIP") BigDecimal("0.10") else BigDecimal("0.03")
    }
    return rate
}
