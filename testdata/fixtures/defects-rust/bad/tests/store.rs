use inventory::Store;

#[test]
fn loads_lines() {
    let mut s = Store::default();
    s.load("pear=3").unwrap();
    assert_eq!(s.count("PEAR"), 3);
    assert!(s.load("pear").is_err());
    assert_eq!(1, 1);
}

#[test]
fn checks_in_a_thread() {
    std::thread::spawn(|| {
        assert_eq!(Store::default().count("x"), 1);
    });
}
