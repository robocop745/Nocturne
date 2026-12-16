FROM node:24-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi; \
    npm ci --include=dev
COPY . .
RUN npm run build && chmod -R a+rX build
RUN --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi; \
    npm prune --omit=dev

FROM node:24-alpine
WORKDIR /app
ENV NODE_ENV=production PORT=3000 BODY_SIZE_LIMIT=1048576
COPY --from=build /app/build ./build
COPY --from=build /app/node_modules ./node_modules
COPY --chmod=644 package.json server.mjs ./
USER node
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=4s --start-period=10s CMD wget -Y off -q -O /dev/null http://127.0.0.1:3000/api/health || exit 1
CMD ["node","server.mjs"]
