FROM node:22-alpine AS build
RUN npm install -g pnpm@9
WORKDIR /app
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY . .
# Vite writes it into the bundle, so changing it needs a new build. The browser
# uses it: it must be an address of the host, not of the Docker network.
ARG VITE_API_URL=http://localhost:8000
RUN VITE_API_URL="$VITE_API_URL" pnpm build && pnpm prune --prod

FROM node:22-alpine
ENV NODE_ENV=production
WORKDIR /app
COPY --from=build /app/package.json ./
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/build ./build
USER node
EXPOSE 3000
CMD ["./node_modules/.bin/remix-serve", "./build/server/index.js"]
