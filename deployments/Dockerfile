# 阶段 1：构建 Go 二进制
FROM golang:1.25-alpine AS backend
WORKDIR /app
RUN apk add --no-cache gcc musl-dev git ca-certificates
COPY go.mod go.sum ./
ENV GOPROXY=https://goproxy.cn,direct
ENV GOSUMDB=sum.golang.google.cn
RUN go mod download -x
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /app/server ./cmd/server && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /app/worker ./cmd/worker && \
    CGO_ENABLED=0 go build -ldflags="-s -w" -o /app/scheduler ./cmd/scheduler

# 阶段 2：最终运行镜像
FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Shanghai
WORKDIR /app
COPY --from=backend /app/server .
COPY --from=backend /app/worker .
COPY --from=backend /app/scheduler .
COPY configs/rbac_model.conf ./configs/

EXPOSE 8080
CMD ["./server"]
