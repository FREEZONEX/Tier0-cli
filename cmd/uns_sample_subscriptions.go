package cmd

import (
	"fmt"
	"strings"

	"github.com/FREEZONEX/Tier0-cli/internal/cmdutil"
	"github.com/spf13/cobra"
)

var unsSampleSubscriptionsCmd = &cobra.Command{
	Use:   "sample-subscriptions",
	Short: "Manage Sample realtime subscriptions",
	Long:  "Create, inspect, update, and delete managed Sample realtime subscriptions.",
}

var unsSampleSubscriptionsCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create an empty Sample subscription",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSampleSubscriptionRequest(cmd, "/openapi/v2/uns/sample-subscriptions", map[string]any{})
	},
}

var unsSampleSubscriptionsGetCmd = &cobra.Command{
	Use:   "get",
	Short: "Get a Sample subscription",
	RunE: func(cmd *cobra.Command, args []string) error {
		subscriptionID, _ := cmd.Flags().GetString("subscription-id")
		subscriptionID = strings.TrimSpace(subscriptionID)
		if subscriptionID == "" {
			return invalidArgument(cmd, "--subscription-id", "--subscription-id is required")
		}
		return runSampleSubscriptionRequest(cmd, "/openapi/v2/uns/sample-subscriptions:get", map[string]any{
			"subscriptionId": subscriptionID,
		})
	},
}

var unsSampleSubscriptionsRegisterCmd = &cobra.Command{
	Use:   "register",
	Short: "Register records on a Sample subscription",
	RunE:  runUnsSampleSubscriptionRegister,
}

var unsSampleSubscriptionsUnregisterCmd = &cobra.Command{
	Use:   "unregister",
	Short: "Unregister records from a Sample subscription",
	RunE:  runUnsSampleSubscriptionUnregister,
}

var unsSampleSubscriptionsDeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete a Sample subscription",
	RunE: func(cmd *cobra.Command, args []string) error {
		subscriptionID, _ := cmd.Flags().GetString("subscription-id")
		subscriptionID = strings.TrimSpace(subscriptionID)
		if subscriptionID == "" {
			return invalidArgument(cmd, "--subscription-id", "--subscription-id is required")
		}
		return runSampleSubscriptionRequest(cmd, "/openapi/v2/uns/sample-subscriptions:delete", map[string]any{
			"subscriptionId": subscriptionID,
		})
	},
}

func init() {
	addSubscriptionScopeFlags(unsSampleSubscriptionsRegisterCmd)
	addSubscriptionScopeFlags(unsSampleSubscriptionsUnregisterCmd)

	unsSampleSubscriptionsGetCmd.Flags().String("subscription-id", "", "Subscription ID (required)")
	unsSampleSubscriptionsDeleteCmd.Flags().String("subscription-id", "", "Subscription ID (required)")
	addDryRunFlag(unsSampleSubscriptionsCreateCmd)
	addDryRunFlag(unsSampleSubscriptionsRegisterCmd)
	addDryRunFlag(unsSampleSubscriptionsUnregisterCmd)
	addDryRunFlag(unsSampleSubscriptionsDeleteCmd)

	unsSampleSubscriptionsCmd.AddCommand(
		unsSampleSubscriptionsCreateCmd,
		unsSampleSubscriptionsGetCmd,
		unsSampleSubscriptionsRegisterCmd,
		unsSampleSubscriptionsUnregisterCmd,
		unsSampleSubscriptionsDeleteCmd,
	)
}

func addSubscriptionScopeFlags(command *cobra.Command) {
	command.Flags().String("subscription-id", "", "Subscription ID (required)")
	command.Flags().String("collection-id", "", "Collection ID (required)")
	command.Flags().StringSlice("record-id", nil, "Record ID(s) (repeatable, required)")
	command.Flags().Int64("expected-version", 0, "Expected subscription version (required)")
}

func runUnsSampleSubscriptionRegister(cmd *cobra.Command, args []string) error {
	return runUnsSampleSubscriptionScope(cmd, "/openapi/v2/uns/sample-subscriptions:register")
}

func runUnsSampleSubscriptionUnregister(cmd *cobra.Command, args []string) error {
	return runUnsSampleSubscriptionScope(cmd, "/openapi/v2/uns/sample-subscriptions:unregister")
}

func runUnsSampleSubscriptionScope(cmd *cobra.Command, endpoint string) error {
	subscriptionID, _ := cmd.Flags().GetString("subscription-id")
	collectionID, _ := cmd.Flags().GetString("collection-id")
	recordIDs, _ := cmd.Flags().GetStringSlice("record-id")
	expectedVersion, _ := cmd.Flags().GetInt64("expected-version")
	subscriptionID = strings.TrimSpace(subscriptionID)
	collectionID = strings.TrimSpace(collectionID)
	recordIDs = cleanSampleRecordIDs(recordIDs)
	if subscriptionID == "" {
		return invalidArgument(cmd, "--subscription-id", "--subscription-id is required")
	}
	if collectionID == "" {
		return invalidArgument(cmd, "--collection-id", "--collection-id is required")
	}
	if len(recordIDs) == 0 {
		return invalidArgument(cmd, "--record-id", "at least one --record-id is required")
	}
	if expectedVersion < 1 {
		return invalidArgument(cmd, "--expected-version", "--expected-version must be at least 1")
	}
	return runSampleSubscriptionRequest(cmd, endpoint, map[string]any{
		"subscriptionId":  subscriptionID,
		"collectionId":    collectionID,
		"recordIds":       recordIDs,
		"expectedVersion": expectedVersion,
	})
}

func runSampleSubscriptionRequest(cmd *cobra.Command, endpoint string, payload map[string]any) error {
	if handled, err := writeDryRun(cmd, "POST", endpoint, payload); handled {
		return err
	}
	jsonMode, _ := cmd.Flags().GetBool("json")
	debug, _ := cmd.Flags().GetBool("debug")
	resp, err := cmdutil.DoAPI(cmd.Context(), endpoint, "POST", cmdutil.JSONString(payload), debug)
	if err != nil {
		return cmdutil.HandleCommandError(cmd.ErrOrStderr(), err, jsonMode)
	}
	if err := cmdutil.CheckResponse(resp); err != nil {
		return cmdutil.HandleCommandError(cmd.ErrOrStderr(), err, jsonMode)
	}
	fmt.Fprintln(cmd.OutOrStdout(), resp)
	return nil
}
