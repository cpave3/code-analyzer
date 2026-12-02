func greet(name: String) -> String {
    let n = name.trimmingCharacters(in: .whitespaces)
    return n.isEmpty ? "hello" : "hello \(n)"
}
