package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/FREEZONEX/Tier0-cli/internal/cmdutil"
	"github.com/spf13/cobra"
)

var unsSubscribeCmd = &cobra.Command{
	Use:   "subscribe",
	Short: "Subscribe to collection Sample changes over SSE",
	Long: "Subscribe to collection Sample changes over Server-Sent Events.\n\n" +
		"Provide either --subscription-id for a managed subscription, or\n" +
		"--collection-id with one or more --record-id values for a direct stream.\n" +
		"Use --count or --timeout for bounded automation.\n\n" +
		"Examples:\n" +
		"  tier0 uns subscribe --collection-id <collection-id> --record-id <record-id> --timeout 30s --json\n" +
		"  tier0 uns subscribe --subscription-id <subscription-id> --count 1 --timeout 30s --json",
	RunE: runUnsSubscribe,
}

type sampleSSEOutput struct {
	Event   string `json:"event"`
	Data    any    `json:"data,omitempty"`
	RawData string `json:"rawData,omitempty"`
	Heart   bool   `json:"heartbeat,omitempty"`
}

func init() {
	unsSubscribeCmd.Flags().String("subscription-id", "", "Managed subscription ID")
	unsSubscribeCmd.Flags().String("collection-id", "", "Collection ID for direct subscription")
	unsSubscribeCmd.Flags().StringSlice("record-id", nil, "Record ID(s) for direct subscription (repeatable)")
	unsSubscribeCmd.Flags().Bool("no-snapshot", false, "Skip the initial snapshot frame")
	unsSubscribeCmd.Flags().Int64("freshness-ms", 0, "Freshness window in milliseconds (1..86400000)")
	unsSubscribeCmd.Flags().Int("count", 0, "Exit after receiving this many non-heartbeat events (0 means unlimited)")
	unsSubscribeCmd.Flags().Duration("timeout", 0, "Exit after this duration (0 means no overall timeout)")
	unsSubscribeCmd.Flags().String("format", "pretty", "Output format: pretty, ndjson, or raw")
}

func runUnsSubscribe(command *cobra.Command, args []string) error {
	subscriptionID, _ := command.Flags().GetString("subscription-id")
	collectionID, _ := command.Flags().GetString("collection-id")
	recordIDs, _ := command.Flags().GetStringSlice("record-id")
	noSnapshot, _ := command.Flags().GetBool("no-snapshot")
	freshnessMs, _ := command.Flags().GetInt64("freshness-ms")
	count, _ := command.Flags().GetInt("count")
	timeout, _ := command.Flags().GetDuration("timeout")
	format, _ := command.Flags().GetString("format")
	jsonMode, _ := command.Flags().GetBool("json")
	debug, _ := command.Flags().GetBool("debug")

	subscriptionID = strings.TrimSpace(subscriptionID)
	collectionID = strings.TrimSpace(collectionID)
	recordIDs = cleanSampleRecordIDs(recordIDs)
	if subscriptionID != "" {
		if collectionID != "" || len(recordIDs) > 0 {
			return invalidArgument(command, "--subscription-id", "--subscription-id cannot be combined with --collection-id or --record-id")
		}
	} else {
		if collectionID == "" {
			return invalidArgument(command, "--collection-id", "specify --subscription-id or --collection-id with --record-id")
		}
		if len(recordIDs) == 0 {
			return invalidArgument(command, "--record-id", "at least one --record-id is required for a direct subscription")
		}
	}
	if freshnessMs < 0 || freshnessMs > (24*time.Hour).Milliseconds() {
		return invalidArgument(command, "--freshness-ms", "--freshness-ms must be between 1 and 86400000")
	}
	if count < 0 {
		return invalidArgument(command, "--count", "--count cannot be negative")
	}
	if timeout < 0 {
		return invalidArgument(command, "--timeout", "--timeout cannot be negative")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if jsonMode {
		if command.Flags().Changed("format") && format != "ndjson" {
			return invalidArgument(command, "--json/--format", "--json requires --format ndjson")
		}
		format = "ndjson"
	}
	if format != "pretty" && format != "ndjson" && format != "raw" {
		return invalidArgument(command, "--format", "--format must be pretty, ndjson, or raw")
	}

	query := url.Values{}
	if subscriptionID != "" {
		query.Set("subscriptionId", subscriptionID)
	} else {
		query.Set("collectionId", collectionID)
		for _, recordID := range recordIDs {
			query.Add("recordIds", recordID)
		}
	}
	if noSnapshot {
		query.Set("includeSnapshot", "false")
	}
	if freshnessMs > 0 {
		query.Set("freshnessMs", strconv.FormatInt(freshnessMs, 10))
	}
	endpoint := "/openapi/v2/uns/samples:subscribe?" + query.Encode()

	ctx, stop := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	resp, err := cmdutil.StreamAPI(ctx, endpoint, debug)
	if err != nil {
		return cmdutil.HandleCommandError(command.ErrOrStderr(), err, jsonMode)
	}
	defer resp.Body.Close()

	received := 0
	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	for {
		event, data, err := readSSEEvent(reader)
		if err != nil {
			if err == io.EOF || ctx.Err() != nil {
				return nil
			}
			return internalCommandError(command, "failed to read Sample SSE stream", err)
		}
		if event == "" && data == "" {
			continue
		}
		if err := writeSampleSSEEvent(command, format, event, data); err != nil {
			return internalCommandError(command, "failed to write Sample SSE event", err)
		}
		if event == "reset" {
			return nil
		}
		if event != "heartbeat" {
			received++
			if count > 0 && received >= count {
				return nil
			}
		}
	}
}

func cleanSampleRecordIDs(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || value == "[]" {
			continue
		}
		cleaned = append(cleaned, value)
	}
	return cleaned
}

func readSSEEvent(reader *bufio.Reader) (event, data string, err error) {
	var dataLines []string
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil && len(line) == 0 {
			if len(dataLines) > 0 || event != "" {
				return event, strings.Join(dataLines, "\n"), nil
			}
			return "", "", readErr
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if len(dataLines) > 0 || event != "" {
				return event, strings.Join(dataLines, "\n"), nil
			}
			if readErr != nil {
				return "", "", readErr
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			field, value = line, ""
		} else if strings.HasPrefix(value, " ") {
			value = value[1:]
		}
		switch field {
		case "event":
			event = value
		case "data":
			dataLines = append(dataLines, value)
		}
		if readErr != nil {
			if len(dataLines) > 0 || event != "" {
				return event, strings.Join(dataLines, "\n"), nil
			}
			return "", "", readErr
		}
	}
}

func writeSampleSSEEvent(command *cobra.Command, format, event, data string) error {
	stdout := command.OutOrStdout()
	if event == "" {
		event = "message"
	}
	switch format {
	case "raw":
		_, err := fmt.Fprintln(stdout, data)
		return err
	case "ndjson":
		output := sampleSSEOutput{Event: event, Heart: event == "heartbeat"}
		if data != "" {
			if json.Unmarshal([]byte(data), &output.Data) != nil {
				output.RawData = data
			}
		}
		return json.NewEncoder(stdout).Encode(output)
	default:
		fmt.Fprintf(stdout, "[%s]\n", event)
		var value any
		if json.Unmarshal([]byte(data), &value) == nil {
			pretty, _ := json.MarshalIndent(value, "", "  ")
			fmt.Fprintln(stdout, string(pretty))
		} else if data != "" {
			fmt.Fprintln(stdout, data)
		}
		return nil
	}
}
