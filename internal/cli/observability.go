package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/mitian233/syfo-bridge-go/internal/client"
	"github.com/mitian233/syfo-bridge-go/internal/service"
)

func handleObservability(ctx context.Context, c *client.SyfoClient, flags *parsedArgs, streams IO) (int, error) {
	slug, err := c.GetDefaultServer(flags.strings["server"])
	if err != nil {
		return 1, err
	}
	args := flags.positionals
	var result map[string]any
	kind := "outcome"
	if args[0] == "delivery" {
		if len(args) != 2 {
			return 1, fmt.Errorf("Usage: syfo-bridge delivery <messageId>")
		}
		result, err = service.GetMessageDeliveryOutcome(ctx, c, slug, args[1])
	} else {
		kind = args[1]
		if len(args) != 3 {
			return 1, fmt.Errorf("Usage: syfo-bridge agent %s <agent>", kind)
		}
		if kind == "deliveries" {
			result, err = service.ListAgentDeliveries(ctx, c, slug, args[2], flags.strings["message-id"], flags.ints["limit"])
		} else {
			result, err = service.ListAgentActivities(ctx, c, slug, args[2], flags.strings["before"], flags.ints["limit"])
		}
	}
	if err != nil {
		return 1, err
	}
	if flags.bools["json"] {
		return 0, emitJSON(streams.Stdout, result)
	}
	return 0, formatObservability(streams.Stdout, kind, result)
}

func formatObservability(w io.Writer, kind string, result map[string]any) error {
	if kind == "outcome" {
		if outcome := strField(result, kind); outcome != "" {
			_, err := fmt.Fprintln(w, "Delivery:", outcome)
			return err
		}
	}
	rows, ok := result[kind].([]any)
	if !ok || kind == "outcome" {
		return json.NewEncoder(w).Encode(result)
	}
	if len(rows) == 0 {
		_, err := fmt.Fprintf(w, "(no %s)\n", kind)
		return err
	}
	for _, row := range rows {
		item, _ := row.(map[string]any)
		label, detail := strField(item, "activity"), item["detail"]
		if kind == "deliveries" {
			label, detail = strField(item, "state"), item["lastError"]
		}
		if label == "" {
			if err := json.NewEncoder(w).Encode(row); err != nil {
				return err
			}
			continue
		}
		parts := []string{label}
		if created := strField(item, "createdAt"); created != "" {
			parts = append(parts, created)
		}
		if kind == "deliveries" {
			if id := strField(item, "messageId"); id != "" {
				parts = append(parts, "message="+id)
			}
			if reason := strField(item, "wakeReason"); reason != "" {
				parts = append(parts, "wake="+reason)
			}
		}
		if detail != nil && detail != "" {
			text, ok := detail.(string)
			if !ok {
				b, err := json.Marshal(detail)
				if err != nil {
					return err
				}
				text = string(b)
			}
			parts = append(parts, text)
		}
		if _, err := fmt.Fprintln(w, strings.Join(parts, " ")); err != nil {
			return err
		}
	}
	return nil
}
