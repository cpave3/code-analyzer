use inventory::Store;

#[test]
fn loads_lines() {
    let mut s = Store::default();
    s.load("pear=3").unwrap();
    assert_eq!(s.count("PEAR"), 3);
    assert!(s.load("pear").is_err());
}
