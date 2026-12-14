FROM getmeili/meilisearch:v1.15.2
RUN chown 1000:1000 /meili_data
USER 1000:1000
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s CMD curl -fsS http://127.0.0.1:7700/health || exit 1
