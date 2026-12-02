package shop.service

import shop.api.OrderController
import shop.domain.Order

class OrderService(private val orders: Map<String, Order>) {
    fun find(id: String): Order? = orders[id]

    fun databaseUrl(): String = System.getenv("DB_URL") ?: "jdbc:h2:mem:shop"

    fun controller(): OrderController = OrderController(this)
}
