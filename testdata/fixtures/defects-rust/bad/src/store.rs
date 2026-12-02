use std::collections::HashMap;
use std::io::Write;

use serde::Serialize;

use crate::api::answer;
use crate::util::normalise;

/// Item counts by normalised name.
#[derive(Debug, Default, Serialize)]
pub struct Store {
    counts: HashMap<String, u32>,
}

impl Store {
    pub fn add(&mut self, name: &str, n: u32) {
        *self.counts.entry(normalise(name)).or_default() += n;
    }

    pub fn describe(&self, name: &str) -> String {
        answer(self, name)
    }

    pub fn count(&self, name: &str) -> u32 {
        self.counts.get(&normalise(name)).copied().unwrap_or(0)
    }

    pub fn load(&mut self, line: &str) -> Result<(), String> {
        let (name, n) = line.split_once('=').ok_or("missing =")?;
        match n.trim().parse::<u32>() {
            Ok(n) => self.add(name, n),
            Err(e) => return Err(format!("{name}: {e}")),
        }
        Ok(())
    }

    pub fn dump(&self, out: &mut impl Write) -> std::io::Result<()> {
        let suffix = std::env::var("TRIM_SUFFIX").ok();
        for (name, n) in &self.counts {
            writeln!(out, "{name}={n}{}", suffix.as_deref().unwrap_or(""))?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn store_with(name: &str) -> Store {
        let mut s = Store::default();
        s.add(name, 2);
        s
    }

    #[test]
    fn counts_by_normalised_name() {
        assert_eq!(store_with("Apple ").count("apple"), 2);
    }
}
