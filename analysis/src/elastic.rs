//! Optional Elasticsearch sink. When `ELASTIC_URL` is unset the client is inert
//! and every method is a no-op, so the engine runs fully on Postgres and stays
//! free. When set, events are additionally indexed for search/aggregation.

use crate::model::BattleEvent;
use reqwest::{redirect, Url};
use uuid::Uuid;

const INDEX: &str = "adm-battle-events";

#[derive(Clone)]
pub struct ElasticClient {
    /// `ELASTIC_URL`, validated once. Every request keeps its scheme, host and
    /// port; only fixed path segments and parsed UUIDs are appended.
    base: Option<Url>,
    http: reqwest::Client,
}

impl ElasticClient {
    pub fn new(base: Option<String>) -> Self {
        let base = base.and_then(|b| {
            let url = parse_base(&b);
            if url.is_none() {
                // The value is not logged: it may carry credentials.
                tracing::warn!("ELASTIC_URL is not a plain http(s) URL; elastic disabled");
            }
            url
        });
        Self {
            base,
            // A redirect could send events and searches to another host.
            http: reqwest::Client::builder()
                .redirect(redirect::Policy::none())
                .build()
                .expect("build elastic HTTP client"),
        }
    }

    pub fn enabled(&self) -> bool {
        self.base.is_some()
    }

    /// Create the index if it does not exist. Best-effort; failures are logged.
    pub async fn ensure_index(&self) {
        let Some(base) = &self.base else { return };
        let url = endpoint(base, &[INDEX]);
        // PUT is idempotent-ish: a 400 "already exists" is fine.
        match self.http.put(url).json(&serde_json::json!({
            "mappings": {
                "properties": {
                    "ts":        { "type": "date" },
                    "team":      { "type": "keyword" },
                    "kind":      { "type": "keyword" },
                    "technique": { "type": "keyword" },
                    "outcome":   { "type": "keyword" },
                    "target":    { "type": "keyword" },
                    "session_id":{ "type": "keyword" },
                    "severity":  { "type": "integer" },
                    "detail":    { "type": "text" }
                }
            }
        })).send().await {
            Ok(resp) => tracing::info!("elastic ensure_index: {}", resp.status()),
            Err(e) => tracing::warn!("elastic ensure_index failed: {e}"),
        }
    }

    /// Index a single event. No-op when disabled.
    pub async fn index(&self, ev: &BattleEvent) {
        let Some(base) = &self.base else { return };
        // The id comes from the ingest request. Only a UUID may reach the path.
        let Ok(id) = Uuid::parse_str(&ev.id) else {
            tracing::warn!("elastic index skipped: event id is not a UUID");
            return;
        };
        let url = endpoint(base, &[INDEX, "_doc", &id.to_string()]);
        if let Err(e) = self.http.put(url).json(ev).send().await {
            tracing::warn!("elastic index failed: {e}");
        }
    }

    /// Passthrough search. Returns the raw Elasticsearch response body, or an
    /// error message when disabled.
    pub async fn search(&self, query: serde_json::Value) -> Result<serde_json::Value, String> {
        let Some(base) = &self.base else {
            return Err("elastic disabled (ELASTIC_URL unset)".into());
        };
        let url = endpoint(base, &[INDEX, "_search"]);
        let body = serde_json::json!({
            "size": 50,
            "query": query,
            "sort": [{ "ts": { "order": "desc" } }]
        });
        self.http
            .post(url)
            .json(&body)
            .send()
            .await
            .map_err(|e| e.to_string())?
            .json::<serde_json::Value>()
            .await
            .map_err(|e| e.to_string())
    }
}

fn parse_base(raw: &str) -> Option<Url> {
    let url = Url::parse(raw).ok()?;
    let plain = matches!(url.scheme(), "http" | "https")
        && url.has_host()
        && url.query().is_none()
        && url.fragment().is_none();
    plain.then_some(url)
}

fn endpoint(base: &Url, segments: &[&str]) -> Url {
    let mut url = base.clone();
    url.path_segments_mut()
        .expect("http(s) URLs have path segments")
        .pop_if_empty()
        .extend(segments);
    url
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::{Arc, Mutex};
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpListener;

    /// Minimal HTTP server: records each request line and answers `response`.
    async fn server(response: String) -> (String, Arc<Mutex<Vec<String>>>) {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let base = format!("http://{}", listener.local_addr().unwrap());
        let seen = Arc::new(Mutex::new(Vec::new()));
        let log = seen.clone();
        tokio::spawn(async move {
            while let Ok((mut sock, _)) = listener.accept().await {
                let mut buf = [0u8; 4096];
                let n = sock.read(&mut buf).await.unwrap_or(0);
                let head = String::from_utf8_lossy(&buf[..n]);
                log.lock()
                    .unwrap()
                    .push(head.lines().next().unwrap_or("").to_string());
                let _ = sock.write_all(response.as_bytes()).await;
            }
        });
        (base, seen)
    }

    const OK: &str = "HTTP/1.1 200 OK\r\ncontent-length: 2\r\nconnection: close\r\n\r\n{}";

    fn event(id: &str) -> BattleEvent {
        serde_json::from_value(serde_json::json!({ "id": id, "team": "red", "kind": "attack" }))
            .unwrap()
    }

    #[tokio::test]
    async fn index_refuses_ids_that_would_change_the_path() {
        let (base, seen) = server(OK.to_string()).await;
        let es = ElasticClient::new(Some(base));
        for id in [
            "../../_cluster/settings",
            "..%2F..%2F_cluster%2Fsettings",
            "x?pipeline=evil",
            "x#fragment",
        ] {
            es.index(&event(id)).await;
        }
        assert!(seen.lock().unwrap().is_empty(), "{:?}", seen.lock().unwrap());
    }

    #[tokio::test]
    async fn index_uses_the_fixed_document_path() {
        let (base, seen) = server(OK.to_string()).await;
        let es = ElasticClient::new(Some(format!("{base}/prefix/")));
        es.index(&event("6F9619FF-8B86-D011-B42D-00C04FC964FF"))
            .await;
        assert_eq!(
            *seen.lock().unwrap(),
            ["PUT /prefix/adm-battle-events/_doc/6f9619ff-8b86-d011-b42d-00c04fc964ff HTTP/1.1"]
        );
    }

    #[tokio::test]
    async fn redirects_are_not_followed() {
        let (other, other_seen) = server(OK.to_string()).await;
        let (base, seen) = server(format!(
            "HTTP/1.1 307 Temporary Redirect\r\nlocation: {other}/stolen\r\ncontent-length: 0\r\nconnection: close\r\n\r\n"
        ))
        .await;
        let es = ElasticClient::new(Some(base));
        es.ensure_index().await;
        es.index(&event("6f9619ff-8b86-d011-b42d-00c04fc964ff"))
            .await;
        let _ = es.search(serde_json::json!({ "match_all": {} })).await;
        assert_eq!(seen.lock().unwrap().len(), 3);
        assert!(other_seen.lock().unwrap().is_empty());
    }

    #[test]
    fn only_http_and_https_base_urls_are_accepted() {
        for bad in [
            "file:///etc/passwd",
            "ftp://es.example",
            "not a url",
            "http://es.example/?x=1",
        ] {
            assert!(!ElasticClient::new(Some(bad.into())).enabled(), "{bad}");
        }
        assert!(ElasticClient::new(Some("https://user:pw@es.example:443".into())).enabled());
    }
}
