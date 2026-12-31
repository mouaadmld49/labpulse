FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY migrations migrations
COPY VERSION .
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w -X labpulse/internal/server.Version=$(cat VERSION)" -o /out/ ./cmd/server ./cmd/simulator
RUN GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -X labpulse/internal/agent.Version=$(cat VERSION)" -o /agents/windows/labpulse-agent.exe ./cmd/agent
RUN GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X labpulse/internal/agent.Version=$(cat VERSION)" -o /agents/linux/labpulse-agent ./cmd/agent

RUN GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /setup/Installer-LabPulse.exe ./cmd/setup
RUN GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /setup/installer-labpulse ./cmd/setup

FROM scratch AS setup
COPY --from=build /setup /

# `make agent` copies these programs to bin/.
FROM scratch AS agents
COPY --from=build /agents /

# Signs the agents: used by sign-agents.sh, never on a server.
FROM build AS build-tools
RUN go build -trimpath -ldflags="-s -w" -o /tools/ ./cmd/release
FROM scratch AS tools
COPY --from=build-tools /tools /

FROM scratch AS simulator
COPY --from=build /out/simulator /simulator
ENTRYPOINT ["/simulator"]

# Empty image: only the programs, no shell.
# The program that makes the PDF files. Checked by its SHA-256.
FROM golang:1.27.5-alpine AS typst
ADD --checksum=sha256:a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c \
	https://github.com/typst/typst/releases/download/v0.15.1/typst-x86_64-unknown-linux-musl.tar.xz /typst.tar.xz
RUN tar -xJf /typst.tar.xz -C / && mv /typst-x86_64-unknown-linux-musl/typst /typst

FROM scratch AS server
COPY --from=build /out/server /server
COPY --from=typst /typst /typst
ENV LABPULSE_TYPST=/typst
USER 65532:65532
ENTRYPOINT ["/server"]
CMD ["serve"]
