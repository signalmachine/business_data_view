package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"

	"openai_sdk_helper/agent"
)

// 1. Define arguments for tool execution
type lookupArgs struct {
	Query string `json:"query" jsonschema_description:"search term"`
	Limit *int   `json:"limit" jsonschema:"nullable" jsonschema_description:"max results; pass null for default of 5"`
}

// 2. Define schema for structured extraction
type InvoiceDetail struct {
	InvoiceNumber string `json:"invoice_number" jsonschema_description:"The unique identifier for the invoice"`
	Vendor        string `json:"vendor" jsonschema_description:"Company or entity billing the invoice"`
	TotalAmount   string `json:"total_amount" jsonschema_description:"Total amount due as a string to preserve precision"`
}

// Pre-compute schemas once at application startup
var lookupSchema = agent.SchemaFor[lookupArgs]()
var invoiceSchema = agent.SchemaFor[InvoiceDetail]()

// Define a tool that integrates database search
func lookupTool(search func(query string, limit int) ([]string, error)) agent.Tool {
	return agent.Tool{
		Name:        "lookup",
		Description: "Search for records matching a query",
		Schema:      lookupSchema,
		Handler: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var a lookupArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return "", fmt.Errorf("bad arguments: %w", err)
			}
			limit := 5
			if a.Limit != nil {
				limit = *a.Limit
			}
			results, err := search(a.Query, limit)
			if err != nil {
				return "", err
			}
			b, _ := json.Marshal(results)
			return string(b), nil
		},
	}
}

func main() {
	// Load environment variables from .env file (if present)
	if err := loadEnv(".env"); err != nil {
		fmt.Printf("Warning: error loading .env file: %v\n", err)
	}

	fmt.Println("OpenAI Go SDK Helper Package Demo")
	fmt.Println("=================================")
	fmt.Println()

	// Feature 1: Schema Generation & Verification
	fmt.Println("[Feature 1] Schema Reflection:")
	fmt.Println("------------------------------")
	schemaJSON, _ := json.MarshalIndent(lookupSchema, "", "  ")
	fmt.Printf("Generated Strict Tool Schema:\n%s\n\n", string(schemaJSON))

	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		fmt.Println("WARNING: OPENAI_API_KEY environment variable is not set.")
		fmt.Println("Skipping live API runs. Set OPENAI_API_KEY to execute full demos.")
		return
	}

	ctx := context.Background()
	oai := openai.NewClient()
	
	// Create Client wrapper (using gpt-4o-mini which supports the Responses API)
	client := agent.New(oai, "gpt-4o-mini")
	client.Instructions = "You help users query their business dataset and extract transaction data. Always use lookup tool to verify queries."

	// Set up order-stable ToolSet
	tools := agent.NewToolSet(lookupTool(myAppSearchFunction))

	// Tracing hooks
	hooks := &agent.Hooks{
		OnToolCall:   func(name, args string) { fmt.Printf("   [HOOK] Tool Call: %s(%s)\n", name, args) },
		OnToolResult: func(name, result string, err error) { fmt.Printf("   [HOOK] Tool Result: %s -> err:%v\n", name, err) },
	}

	// Feature 2: Self-Managed History Loop (Run)
	fmt.Println("[Feature 2] Self-Managed Turn (agent.Client.Run):")
	fmt.Println("-------------------------------------------------")
	items := []responses.ResponseInputItemUnionParam{
		agent.UserMessage("Search for pending invoices, please limit results to 2"),
	}
	result, err := client.Run(ctx, items, tools, hooks)
	if err != nil {
		fmt.Printf("Self-Managed Error: %v\n", err)
	} else {
		fmt.Printf("Resulting Answer: %s\n\n", agent.OutputText(result.Response))
	}

	// Feature 3: Server-Chained Conversation Loop (RunChained)
	fmt.Println("[Feature 3] Server-Chained Turn (agent.Client.RunChained):")
	fmt.Println("----------------------------------------------------------")
	fmt.Println("Turn 1: Querying first item...")
	chainedTurn1, err := client.RunChained(ctx, "", "Find transactions under invoices", tools, hooks)
	if err != nil {
		fmt.Printf("Chained Turn 1 Error: %v\n", err)
	} else {
		fmt.Printf("Answer 1: %s\n\n", agent.OutputText(chainedTurn1.Response))

		fmt.Println("Turn 2: Querying follow-up chaining response ID...")
		chainedTurn2, err := client.RunChained(ctx, chainedTurn1.LastResponseID, "limit the count to 1", tools, hooks)
		if err != nil {
			fmt.Printf("Chained Turn 2 Error: %v\n", err)
		} else {
			fmt.Printf("Answer 2: %s\n\n", agent.OutputText(chainedTurn2.Response))
		}
	}

	// Feature 4: Streaming Output Loop (RunStreaming)
	fmt.Println("[Feature 4] Streaming Text Output (agent.Client.RunStreaming):")
	fmt.Println("--------------------------------------------------------------")
	fmt.Print("Streaming Output: ")
	streamItems := []responses.ResponseInputItemUnionParam{
		agent.UserMessage("Tell me what invoices you found and describe them in one sentence."),
	}
	_, err = client.RunStreaming(ctx, streamItems, tools, hooks, func(delta string) {
		fmt.Print(delta)
	})
	if err != nil {
		fmt.Printf("\nStreaming Error: %v\n", err)
	}
	fmt.Println()

	// Feature 5: Structured Schema Extraction (Structured)
	fmt.Println("[Feature 5] Structured Data Extraction (agent.Structured):")
	fmt.Println("---------------------------------------------------------")
	invoiceText := "We received invoice #INV-9092 from Stripe Inc. for the amount of $450.00."
	fmt.Printf("Extracting structured info from: %q\n", invoiceText)
	
	extractedInfo, _, err := agent.Structured[InvoiceDetail](ctx, client, "invoice_detail", invoiceSchema, invoiceText)
	if err != nil {
		fmt.Printf("Structured Extraction Error: %v\n", err)
	} else {
		fmt.Printf("Extracted Object:\n - Invoice: %s\n - Vendor:  %s\n - Amount:  %s\n", 
			extractedInfo.InvoiceNumber, extractedInfo.Vendor, extractedInfo.TotalAmount)
	}
}

func myAppSearchFunction(query string, limit int) ([]string, error) {
	fmt.Printf("   [Database Query] Matching query: %q, Limit: %d\n", query, limit)
	return []string{
		"invoice-101: Pending Stripe transfer ($150.00)",
		"invoice-102: Settled Merchant payout ($2300.00)",
	}, nil
}

// loadEnv reads key=value pairs from the specified file and sets them
// using os.Setenv if they are not already set in the environment.
func loadEnv(filename string) error {
	f, err := os.Open(filename)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // .env is optional
		}
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])

		// Trim quotes if present
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}

		if os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
	return scanner.Err()
}
