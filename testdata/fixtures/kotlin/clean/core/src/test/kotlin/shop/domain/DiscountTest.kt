package shop.domain

import java.math.BigDecimal
import kotlin.test.Test
import kotlin.test.assertEquals

class DiscountTest {
    @Test
    fun memberDiscount() {
        val order = Order("1", listOf(OrderLine("a", 2, BigDecimal(60))), member = true, coupon = null)
        assertEquals(BigDecimal("0.08"), discountRate(order))
    }

    @Test
    fun noDiscount() {
        val order = Order("2", listOf(OrderLine("a", 1, BigDecimal(10))), member = false, coupon = null)
        assertEquals(BigDecimal.ZERO, discountRate(order))
    }
}
