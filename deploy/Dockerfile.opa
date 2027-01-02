# OPA (Open Policy Agent) Dockerfile
FROM openpolicyagent/opa:1.23.3@sha256:012b67c82077e3cefb3e461a619d76f02edc1ecac8bb6c5eb1488946ecf92b74

# Default policy directory is mounted via volume
EXPOSE 8181

ENTRYPOINT ["opa"]
CMD ["run", "--server", "--addr=0.0.0.0:8181", "--log-level=info", "/policies"]
