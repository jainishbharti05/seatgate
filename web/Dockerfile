FROM node:26-alpine AS build
WORKDIR /src
# Dependencies change rarely, so they get their own cached layer.
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# Public by design. Empty means payments go to fakepay.
ARG VITE_STRIPE_PUBLISHABLE_KEY=
# Where the local mail server shows its emails. Empty means there is none.
ARG VITE_MAILBOX_URL=
RUN npm run build

# deploy/compose.yaml mounts the nginx configuration.
FROM nginx:1.31-alpine
COPY --from=build /src/dist /usr/share/nginx/html
