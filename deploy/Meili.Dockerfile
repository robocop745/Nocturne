FROM getmeili/meilisearch:v1.15.2
RUN chown 1000:1000 /meili_data
USER 1000:1000
