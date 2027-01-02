//! Static bearer token for service calls. Two values can be valid at once so a
//! token can be rotated. There is no default: with nothing configured every
//! request is refused.

use std::sync::Arc;

use axum::extract::{Request, State};
use axum::http::{header, HeaderValue, StatusCode};
use axum::middleware::Next;
use axum::response::{IntoResponse, Response};
use axum::Json;
use serde_json::json;
use sha2::{Digest, Sha256};
use subtle::{Choice, ConstantTimeEq};

/// Shortest accepted token (`openssl rand -hex 32` gives 64 characters).
const MIN_TOKEN_LENGTH: usize = 32;

#[derive(Clone)]
pub struct BearerGuard {
    env: &'static str,
    digests: Arc<Vec<[u8; 32]>>,
}

impl BearerGuard {
    /// Read the tokens from `env` and `env_PREVIOUS`.
    pub fn from_env(env: &'static str) -> Self {
        let read = |name: String| std::env::var(name).unwrap_or_default();
        Self::new(env, &read(env.to_string()), &read(format!("{env}_PREVIOUS")))
    }

    pub fn new(env: &'static str, current: &str, previous: &str) -> Self {
        let mut digests = Vec::new();
        for (suffix, value) in [("", current), ("_PREVIOUS", previous)] {
            let value = value.trim();
            if value.len() >= MIN_TOKEN_LENGTH {
                digests.push(digest(value));
            } else if !value.is_empty() {
                tracing::warn!("{env}{suffix} is shorter than 32 characters and is ignored");
            }
        }
        if digests.is_empty() {
            tracing::warn!("{env} is not set (or too short); endpoint disabled");
        }
        Self {
            env,
            digests: Arc::new(digests),
        }
    }

    /// Compares digests, so the comparison time does not depend on the token.
    fn allows(&self, authorization: Option<&HeaderValue>) -> bool {
        let Some((scheme, token)) = authorization
            .and_then(|v| v.to_str().ok())
            .and_then(|v| v.split_once(' '))
        else {
            return false;
        };
        if !scheme.eq_ignore_ascii_case("bearer") {
            return false;
        }
        let presented = digest(token.trim());
        let matched = self
            .digests
            .iter()
            .fold(Choice::from(0), |acc, d| acc | presented.ct_eq(d));
        matched.into()
    }
}

fn digest(value: &str) -> [u8; 32] {
    Sha256::digest(value.as_bytes()).into()
}

/// Middleware: rejects a request before its body is read.
pub async fn require_bearer(
    State(guard): State<BearerGuard>,
    request: Request,
    next: Next,
) -> Response {
    if guard.digests.is_empty() {
        let error = format!("{} is not set (or too short); endpoint disabled", guard.env);
        return (StatusCode::SERVICE_UNAVAILABLE, Json(json!({ "error": error }))).into_response();
    }
    if !guard.allows(request.headers().get(header::AUTHORIZATION)) {
        return (
            StatusCode::UNAUTHORIZED,
            [(header::WWW_AUTHENTICATE, "Bearer")],
            Json(json!({ "error": "unauthorized" })),
        )
            .into_response();
    }
    next.run(request).await
}
