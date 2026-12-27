package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	sdk "github.com/thingspanel/device-connector-sdk-go"
)

func main() {
	info := sdk.FromEnv()
	if info.ServiceIdentifier == "" || info.InstanceID == "" {
		slog.Error("CONNECTOR_SERVICE_IDENTIFIER and CONNECTOR_INSTANCE_ID are required")
		os.Exit(1)
	}
	allow, err := parseCIDRs(os.Getenv("SMA_SPEEDWIRE_ALLOWED_CIDRS"), info.BackendURL != "")
	if err != nil {
		slog.Error("invalid SMA operator allowlist")
		os.Exit(1)
	}
	recv, err := listenReceiver(os.Getenv("SMA_SPEEDWIRE_INTERFACE"), allow, info.BackendURL != "")
	if err != nil {
		slog.Error("passive Speedwire socket unavailable")
		os.Exit(1)
	}
	defer recv.close()
	h := newHandler(info, allow)
	h.receiver = recv
	defer h.clearBindings()
	server := sdk.NewServer(info, h)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go startReconciliation(ctx, server.Platform(), h)
	if err := server.Run(ctx); err != nil {
		slog.Error("connector stopped", "error", err)
		os.Exit(1)
	}
}
