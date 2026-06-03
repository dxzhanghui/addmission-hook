# Compile
FROM 10.12.10.149:80/cicd/golang:1.23 AS builder

WORKDIR /src
COPY . /src

ARG VERSION
ENV VERSION=${VERSION}
ENV GOINSECURE=gitlab.yellow.virtaitech.com
ENV GOPRIVATE=gitlab.yellow.virtaitech.com
RUN make

# Build image
FROM  10.12.10.149:80/base/alpine:3.20

ARG uid=65530
ARG gid=65530
ARG user=orion
ARG group=orion

RUN addgroup -g ${gid} ${group} \
    && adduser -u ${uid} -G ${group} -D ${user}

COPY --from=builder /src/k8s-admission-webhooks /k8s-admission-webhooks

# Set capabilities for listen 443 port on running with non-root user
RUN apk add libcap \
  && setcap cap_net_bind_service+eip k8s-admission-webhooks \
  && ln -s /k8s-admission-webhooks /usr/local/bin/ \
  && apk upgrade libssl3 libcrypto3

USER orion

CMD ["/k8s-admission-webhooks"]
