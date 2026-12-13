FROM golang:1.24-bookworm AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/az3d-server .

FROM php:8.3-cli-bookworm

WORKDIR /app

RUN apt-get update \
  && apt-get install -y --no-install-recommends \
    ca-certificates \
    tzdata \
    git \
    unzip \
    libxml2-dev \
    libzip-dev \
    libpng-dev \
    libjpeg62-turbo-dev \
    libfreetype6-dev \
    libicu-dev \
  && docker-php-ext-configure gd --with-freetype --with-jpeg \
  && docker-php-ext-install -j$(nproc) soap gd zip intl \
  && rm -rf /var/lib/apt/lists/*

COPY --from=composer:2 /usr/bin/composer /usr/bin/composer

COPY fiscal/composer.json fiscal/composer.lock* /app/fiscal/
RUN COMPOSER_ALLOW_SUPERUSER=1 composer install --working-dir=/app/fiscal --no-dev --no-interaction --optimize-autoloader
COPY fiscal/cli.php /app/fiscal/cli.php
RUN php /app/fiscal/cli.php health | grep -q '"ok":true'

COPY --from=build /out/az3d-server /app/az3d-server

ENV PORT=8080 \
  ENV=production \
  TZ=America/Sao_Paulo \
  DB_HOST=db \
  DB_PORT=5432 \
  DB_SSLMODE=disable \
  NFE_PHP_BIN=php \
  NFE_CLI_PATH=/app/fiscal/cli.php \
  NFE_EXEC_TIMEOUT_SECONDS=45

EXPOSE 8080

CMD ["/app/az3d-server"]
