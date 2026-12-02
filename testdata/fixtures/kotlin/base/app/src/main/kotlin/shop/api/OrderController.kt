package shop.api

import shop.domain.Order
import shop.domain.discountRate
import shop.service.OrderService

class OrderController(private val service: OrderService) {
    fun show(id: String): String {
        val order: Order = service.find(id) ?: return "not found"
        return "${order.id}: ${discountRate(order)}"
    }
}
