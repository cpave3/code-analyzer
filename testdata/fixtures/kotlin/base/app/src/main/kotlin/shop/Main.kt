package shop

import shop.api.OrderController
import shop.service.OrderService

fun main() {
    val controller = OrderController(OrderService(emptyMap()))
    println(controller.show("1"))
}
