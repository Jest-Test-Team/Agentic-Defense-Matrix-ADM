//! The search box accepts a small syntax, turned into structured Elasticsearch
//! clauses here. The input is never handed to `query_string`, so it cannot use
//! wildcards, regular expressions or ranges.
//!
//! `reverse shell` searches all fields; `team:red AND outcome:allowed` requires
//! every listed field; `*` matches everything.

use serde_json::{json, Value};

pub const MAX_QUERY_LENGTH: usize = 200;

const FIELDS: [&str; 6] = [
    "team",
    "kind",
    "technique",
    "outcome",
    "target",
    "session_id",
];

pub fn build(input: &str) -> Result<Value, String> {
    if input.chars().count() > MAX_QUERY_LENGTH {
        return Err(format!("query is longer than {MAX_QUERY_LENGTH} characters"));
    }
    let mut filters = Vec::new();
    let mut words = Vec::new();
    for token in input.split_whitespace() {
        match token.split_once(':') {
            _ if token == "*" || token == "AND" => {}
            Some((field, value)) if FIELDS.contains(&field) && !value.is_empty() => {
                filters.push(json!({ "match": { field: value } }));
            }
            _ => words.push(token),
        }
    }
    if !words.is_empty() {
        filters.push(json!({
            "multi_match": { "query": words.join(" "), "fields": ["*"], "lenient": true }
        }));
    }
    Ok(if filters.is_empty() {
        json!({ "match_all": {} })
    } else {
        json!({ "bool": { "must": filters } })
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn supports_the_dashboard_examples() {
        assert_eq!(build("*").unwrap(), json!({ "match_all": {} }));
        assert_eq!(
            build("team:red AND outcome:allowed").unwrap(),
            json!({ "bool": { "must": [
                { "match": { "team": "red" } },
                { "match": { "outcome": "allowed" } }
            ] } })
        );
        assert_eq!(
            build("reverse shell").unwrap()["bool"]["must"][0]["multi_match"]["query"],
            "reverse shell"
        );
    }

    #[test]
    fn query_syntax_stays_text_and_length_is_limited() {
        for input in ["/.*a.*/", "detail:*x*", "_exists_:labels", "a OR (b)"] {
            let query = build(input).unwrap().to_string();
            assert!(!query.contains("query_string"), "{query}");
            assert!(query.contains("multi_match"), "{query}");
        }
        assert!(build(&"a".repeat(MAX_QUERY_LENGTH)).is_ok());
        assert!(build(&"a".repeat(MAX_QUERY_LENGTH + 1)).is_err());
    }
}
