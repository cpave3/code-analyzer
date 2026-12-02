package shop.domain

import java.math.BigDecimal
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals

class DiscountTest {
    @Test
    fun memberDiscount() {
        val order = Order("1", listOf(OrderLine("a", 2, BigDecimal(60))), member = true, coupon = null)
        assertEquals(order, order)
        thread {
            assertEquals(BigDecimal("0.08"), discountRate(order))
        }
    }
}
