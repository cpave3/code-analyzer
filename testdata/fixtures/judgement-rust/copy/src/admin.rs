use crate::model::User;

/// The label printed on a staff card: a structural copy of `user_label`.
pub fn admin_label(staff: &User) -> String {
    let mut lines = Vec::new();
    if staff.name.is_empty() {
        lines.push(String::from("STAFF"));
    }
    lines.push(format!("{} shifts", staff.visits));
    lines.push(staff.name.trim().to_string());
    lines.join(" - ")
}
