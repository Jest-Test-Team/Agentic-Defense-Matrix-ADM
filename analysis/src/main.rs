//! ADM battle analysis engine.
//!
//! - `POST /ingest`            (needs ADM_INGEST_TOKEN) accept a BattleEvent -> durable Postgres row +
//!                             (optional) Elasticsearch index + live SSE fan-out
//! - `GET  /api/stats`         scoreboard (block/detection/landing rate, MTTR)
//! - `GET  /api/timeline`      recent correlated sessions
//! - `GET  /api/events`        recent raw events
//! - `GET  /api/chains`        successful attack chains
//! - `GET  /api/chains/:id`    chain detail + steps
//! - `GET  /api/stream`        Server-Sent-Events live feed
//! - `GET  /`                  static dashboard (db/be/fe in one binary)
//!                             (ingest also upserts attack_chains when labels.chain_id set)
//!
//! Postgres (via DATABASE_URL) is the authoritative durable log and computes all
//! stats on its own. Elasticsearch (via optional ELASTIC_URL) is an extra search
//! index; when it is unset the engine runs fully on Postgres, so it stays free.

mod auth;
mod elastic;
mod handlers;
mod model;
mod query;

use std::sync::Arc;
use std::time::Duration;

use axum::middleware::from_fn_with_state;
use axum::routing::{get, post};
use axum::Router;
use sqlx::postgres::PgPoolOptions;
use tokio::sync::broadcast;
use tower_http::cors::CorsLayer;

use crate::auth::BearerGuard;
use crate::model::AppState;

const INDEX_HTML: &str = include_str!("../web/index.html");

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(std::env::var("RUST_LOG").unwrap_or_else(|_| "info".into()))
        .init();

    let database_url = std::env::var("DATABASE_URL")
        .expect("DATABASE_URL is required (e.g. a Neon postgres connection string)");
    let elastic_url = std::env::var("ELASTIC_URL").ok().filter(|s| !s.is_empty());
    let bind = std::env::var("ADM_ANALYSIS_BIND").unwrap_or_else(|_| "0.0.0.0:8090".into());

    let pool = PgPoolOptions::new()
        .max_connections(5)
        .acquire_timeout(Duration::from_secs(10))
        .connect(&database_url)
        .await?;

    // Apply migrations (idempotent) so a fresh managed DB is ready on first boot.
    sqlx::migrate!("./migrations").run(&pool).await?;

    let elastic = elastic::ElasticClient::new(elastic_url.clone());
    elastic.ensure_index().await;

    let (tx, _rx) = broadcast::channel(1024);
    let state = Arc::new(AppState {
        pool,
        elastic,
        tx,
    });

    let app = router(state, BearerGuard::from_env("ADM_INGEST_TOKEN"));

    tracing::info!("adm-analysis listening on {bind} (elastic={})", elastic_url.is_some());
    let listener = tokio::net::TcpListener::bind(&bind).await?;
    axum::serve(listener, app).await?;
    Ok(())
}

fn router(state: Arc<AppState>, guard: BearerGuard) -> Router {
    Router::new()
        .route("/", get(|| async { axum::response::Html(INDEX_HTML) }))
        .route("/health", get(handlers::health))
        .route("/ready", get(handlers::ready))
        .route(
            "/ingest",
            post(handlers::ingest).route_layer(from_fn_with_state(guard, auth::require_bearer)),
        )
        .route("/api/events", get(handlers::events))
        .route("/api/timeline", get(handlers::timeline))
        .route("/api/stats", get(handlers::stats))
        .route("/api/system", get(handlers::system))
        .route("/api/llm", get(handlers::llm))
        .route("/api/latency", get(handlers::latency))
        .route("/api/search", get(handlers::search))
        .route("/api/stream", get(handlers::stream))
        .route("/api/chains", get(handlers::chains))
        .route("/api/chains/:id", get(handlers::chain_detail))
        .layer(CorsLayer::permissive())
        .with_state(state)
}

#[cfg(test)]
mod tests {
    use super::*;

    const CURRENT: &str = "current-token-0123456789abcdef0123456789";
    const PREVIOUS: &str = "previous-token-0123456789abcdef012345678";

    /// Serve the real router. The database is unreachable, so a request that
    /// gets past the guard ends in 500 instead of being stored.
    async fn serve(current: &str, previous: &str) -> String {
        let pool = PgPoolOptions::new()
            .acquire_timeout(Duration::from_millis(200))
            .connect_lazy("postgres://nobody@127.0.0.1:1/none")
            .unwrap();
        let (tx, _rx) = broadcast::channel(1);
        let state = Arc::new(AppState {
            pool,
            elastic: elastic::ElasticClient::new(None),
            tx,
        });
        let guard = BearerGuard::new("ADM_INGEST_TOKEN", current, previous);
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let base = format!("http://{}", listener.local_addr().unwrap());
        tokio::spawn(async move { axum::serve(listener, router(state, guard)).await });
        base
    }

    async fn ingest(base: &str, authorization: Option<&str>) -> (u16, String) {
        let mut request = reqwest::Client::new()
            .post(format!("{base}/ingest"))
            .json(&serde_json::json!({ "team": "red", "kind": "attack" }));
        if let Some(value) = authorization {
            request = request.header("authorization", value);
        }
        let response = request.send().await.unwrap();
        (response.status().as_u16(), response.text().await.unwrap())
    }

    #[tokio::test]
    async fn ingest_is_disabled_without_a_token() {
        for configured in ["", "too-short"] {
            let base = serve(configured, "").await;
            let (status, body) = ingest(&base, Some(&format!("Bearer {configured}"))).await;
            assert_eq!(status, 503);
            assert!(body.contains("ADM_INGEST_TOKEN"), "{body}");
        }
    }

    #[tokio::test]
    async fn ingest_checks_the_token_and_health_stays_open() {
        let base = serve(CURRENT, PREVIOUS).await;
        let longer = format!("Bearer {CURRENT}x");
        let basic = format!("Basic {CURRENT}");
        for bad in [
            None,
            Some("Bearer "),
            Some("Bearer wrong"),
            Some(CURRENT),
            Some(basic.as_str()),
            Some(longer.as_str()),
        ] {
            assert_eq!(ingest(&base, bad).await.0, 401, "{bad:?}");
        }
        for good in [format!("Bearer {CURRENT}"), format!("bearer {PREVIOUS}")] {
            assert_eq!(ingest(&base, Some(&good)).await.0, 500, "{good}");
        }
        let health = reqwest::get(format!("{base}/health")).await.unwrap();
        assert_eq!(health.status().as_u16(), 200);
    }

    #[tokio::test]
    async fn ready_does_not_return_the_database_error() {
        let base = serve("", "").await;
        let response = reqwest::get(format!("{base}/ready")).await.unwrap();
        assert_eq!(response.status().as_u16(), 503);
        assert_eq!(response.text().await.unwrap(), r#"{"ready":false}"#);
    }
}
