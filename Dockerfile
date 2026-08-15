FROM golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd

ENV GOTOOLCHAIN=local \
    GOPROXY=off \
    GOSUMDB=off \
    GOMODCACHE=/go/pkg/mod \
    GOCACHE=/root/.cache/go-build

WORKDIR /workspace

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN cp -a /workspace /tmp/build-src \
    && cd /tmp/build-src \
    && go build ./... \
    && rm -rf /tmp/build-src

CMD ["bash"]
