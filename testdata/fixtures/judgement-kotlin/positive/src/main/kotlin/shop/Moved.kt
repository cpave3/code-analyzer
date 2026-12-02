package shop

data class Order(val region: String, val units: Int, val express: Boolean)

fun price(o: Order, unit: Int): Int {
    val fee = shipping(o)
    return o.units * unit + fee
}

private fun shipping(o: Order): Int {
    var fee = 5
    if (o.region == "au" || o.region == "nz") {
        fee = 8
    } else if (o.region == "eu") {
        fee = 12
    }
    if (o.express && o.units > 3) {
        fee *= 3
    } else if (o.express) {
        fee *= 2
    }
    return fee
}
