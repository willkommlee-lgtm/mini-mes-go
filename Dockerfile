# ---- Build stage: compile the Go program ----
FROM golang:1.26 AS build
WORKDIR /src

# Download dependencies first (cached unless go.mod / go.sum change)
COPY go.mod go.sum ./
RUN go mod download

# Copy the source code and build a single static binary
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api
RUN CGO_ENABLED=0 go build -o /out/worker ./cmd/worker

# ---- Run stage: only the binary, nothing else ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
COPY --from=build /out/worker /worker
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/api"]