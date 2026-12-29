# check=skip=InvalidDefaultArgInFrom

# Strillone on Fly.io.
# The Go version comes from .tool-versions: the Fly Deploy workflow passes it.
ARG GO_VERSION

FROM golang:${GO_VERSION}-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY Makefile ./
COPY cmd ./cmd
COPY internal ./internal
# The deploy passes the commit sha, which the root endpoint does not show but
# the startup log line does.
ARG PACKAGER_VERSION=development
ENV CGO_ENABLED=0
RUN make build PACKAGER_VERSION="${PACKAGER_VERSION}"

# Pinned by digest, which Dependabot moves.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /src/bin/strillone /strillone
EXPOSE 4000
CMD ["/strillone"]
