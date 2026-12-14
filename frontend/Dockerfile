FROM node:24-alpine AS build
WORKDIR /app
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build && chmod -R a+rX build && npm prune --omit=dev

FROM node:24-alpine
WORKDIR /app
ENV NODE_ENV=production PORT=3000 BODY_SIZE_LIMIT=1048576
COPY --from=build /app/build ./build
COPY --from=build /app/node_modules ./node_modules
COPY --chmod=644 package.json .
USER node
EXPOSE 3000
CMD ["node","build"]
