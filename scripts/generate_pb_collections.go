package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// PocketBase Schema Data Structures (compatible with PocketBase v0.20 - v0.23+ Import)

type PBCollection struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	System     bool           `json:"system"`
	Schema     []PBField      `json:"schema,omitempty"`
	Fields     []PBFieldV23   `json:"fields,omitempty"`
	Indexes    []string       `json:"indexes"`
	ListRule   *string        `json:"listRule"`
	ViewRule   *string        `json:"viewRule"`
	CreateRule *string        `json:"createRule"`
	UpdateRule *string        `json:"updateRule"`
	DeleteRule *string        `json:"deleteRule"`
	Options    map[string]any `json:"options"`
}

type PBField struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	System      bool           `json:"system"`
	Required    bool           `json:"required"`
	Presentable bool           `json:"presentable"`
	Unique      bool           `json:"unique"`
	Options     map[string]any `json:"options"`
}

type PBFieldV23 struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	System              bool     `json:"system"`
	Required            bool     `json:"required"`
	Presentable         bool     `json:"presentable"`
	PrimaryKey          bool     `json:"primaryKey,omitempty"`
	Hidden              bool     `json:"hidden,omitempty"`
	Max                 *int     `json:"max,omitempty"`
	Min                 *int     `json:"min,omitempty"`
	Pattern             string   `json:"pattern,omitempty"`
	Values              []string `json:"values,omitempty"`
	MaxSelect           *int     `json:"maxSelect,omitempty"`
	CollectionID        string   `json:"collectionId,omitempty"`
	CascadeDelete       bool     `json:"cascadeDelete,omitempty"`
	NoDecimal           bool     `json:"noDecimal,omitempty"`
	OnCreate            bool     `json:"onCreate,omitempty"`
	OnUpdate            bool     `json:"onUpdate,omitempty"`
	AutogeneratePattern string   `json:"autogeneratePattern,omitempty"`
}

// Stable 15-character PocketBase alphanumeric IDs (regex: ^[a-z0-9]{15}$)
var collectionIDs = map[string]string{
	"wm_bank_accounts":           "wmbankacc000001",
	"wm_salaries":                "wmsalary0000001",
	"wm_credit_cards":            "wmcreditcard001",
	"wm_investments":             "wminvestment001",
	"wm_investment_transactions": "wminvtx00000001",
	"wm_loans":                   "wmloan000000001",
	"wm_loan_transactions":       "wmloantx0000001",
	"wm_snapshots":               "wmsnapshot00001",
}

// Model mapping between PocketBase collections and Go struct names
var collectionModelMap = map[string]string{
	"wm_bank_accounts":           "BankAccount",
	"wm_salaries":                "Salary",
	"wm_credit_cards":            "CreditCard",
	"wm_investments":             "Investment",
	"wm_investment_transactions": "InvestmentTransaction",
	"wm_loans":                   "Loan",
	"wm_loan_transactions":       "LoanTransaction",
	"wm_snapshots":               "Snapshot",
}

// Collection display order ensuring parent collections are declared before relations
var collectionOrder = []string{
	"wm_bank_accounts",
	"wm_salaries",
	"wm_credit_cards",
	"wm_investments",
	"wm_investment_transactions",
	"wm_loans",
	"wm_loan_transactions",
	"wm_snapshots",
}

type FieldMetadata struct {
	Name        string
	Type        string
	Required    bool
	Presentable bool
	Unique      bool
	SelectOpts  []string
	RelationCol string
	Min         *int
	Max         *int
}

func main() {
	modelPath := flag.String("model", "internal/services/wealthmanager/model.go", "Path to Go model source file")
	outPath := flag.String("out", "pocketbase_collections.json", "Output file path (use '-' for stdout)")
	rulePreset := flag.String("rules", "public", "Access rule preset: 'public' (open), 'auth' (authenticated users), or 'admin' (admin only)")
	format := flag.String("format", "v0.22", "Output schema format: 'v0.22' (classic schema), 'v0.23' (fields), or 'both'")
	cascade := flag.Bool("cascade", true, "Enable cascade deletion for relations (investments -> transactions, loans -> transactions)")
	includeIndexes := flag.Bool("indexes", false, "Include SQL CREATE INDEX statements (default false to prevent 'no such column' errors on initial PocketBase import)")
	flag.Parse()

	// 1. Parse AST from model.go
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, *modelPath, nil, parser.ParseComments)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing %s: %v\n", *modelPath, err)
		os.Exit(1)
	}

	// 2. Discover struct definitions and comments
	structDefs := make(map[string]*ast.StructType)
	structComments := make(map[string]map[string]string) // structName -> fieldName -> comment

	ast.Inspect(node, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return true
		}

		structDefs[ts.Name.Name] = st
		structComments[ts.Name.Name] = make(map[string]string)

		for _, field := range st.Fields.List {
			if len(field.Names) == 0 {
				continue
			}
			fName := field.Names[0].Name
			comment := ""
			if field.Comment != nil {
				comment = field.Comment.Text()
			}
			structComments[ts.Name.Name][fName] = strings.TrimSpace(comment)
		}
		return true
	})

	// 3. Resolve rule strings
	var defaultRule *string
	emptyStr := ""
	authRule := "@request.auth.id != \"\""

	switch strings.ToLower(*rulePreset) {
	case "auth":
		defaultRule = &authRule
	case "admin":
		defaultRule = nil
	case "public":
		fallthrough
	default:
		defaultRule = &emptyStr
	}

	// 4. Generate collection schemas
	collections := make([]PBCollection, 0, len(collectionOrder))

	for _, colName := range collectionOrder {
		structName := collectionModelMap[colName]
		st, ok := structDefs[structName]
		if !ok {
			fmt.Fprintf(os.Stderr, "Warning: struct %s for collection %s not found in AST\n", structName, colName)
			continue
		}

		colID := collectionIDs[colName]
		if colID == "" {
			colID = fmt.Sprintf("col_%s", colName)
			if len(colID) > 15 {
				colID = colID[:15]
			}
		}

		fieldMetas := extractFields(st, structComments[structName])
		indexes := []string{}
		if *includeIndexes {
			indexes = buildIndexes(colName)
		}

		pbCol := PBCollection{
			ID:         colID,
			Name:       colName,
			Type:       "base",
			System:     false,
			Indexes:    indexes,
			ListRule:   defaultRule,
			ViewRule:   defaultRule,
			CreateRule: defaultRule,
			UpdateRule: defaultRule,
			DeleteRule: defaultRule,
			Options:    make(map[string]any),
		}

		// Build classic v0.22 "schema" format
		if *format == "v0.22" || *format == "both" {
			pbCol.Schema = buildClassicSchema(fieldMetas, *cascade)
		}

		// Build modern v0.23 "fields" format
		if *format == "v0.23" || *format == "both" {
			pbCol.Fields = buildV23Fields(fieldMetas, *cascade)
		}

		collections = append(collections, pbCol)
	}

	// 5. Output JSON
	outBytes, err := json.MarshalIndent(collections, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error formatting JSON: %v\n", err)
		os.Exit(1)
	}

	if *outPath == "-" || *outPath == "" {
		fmt.Println(string(outBytes))
	} else {
		if err := os.WriteFile(*outPath, outBytes, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing to %s: %v\n", *outPath, err)
			os.Exit(1)
		}
		absPath, _ := filepath.Abs(*outPath)
		fmt.Printf("Successfully generated PocketBase collections JSON:\n  File: %s\n  Collections: %d\n  Format: %s\n  Rules: %s\n\n",
			absPath, len(collections), *format, *rulePreset)

		// Print schema overview table
		fmt.Println("Collections Summary:")
		fmt.Println(strings.Repeat("-", 76))
		fmt.Printf("%-28s %-16s %-16s %s\n", "Collection Name", "ID", "Struct", "Fields Count")
		fmt.Println(strings.Repeat("-", 76))
		for _, col := range collections {
			structName := collectionModelMap[col.Name]
			fCount := len(col.Schema)
			if fCount == 0 {
				fCount = len(col.Fields)
			}
			fmt.Printf("%-28s %-16s %-16s %d fields\n", col.Name, col.ID, structName, fCount)
		}
		fmt.Println(strings.Repeat("-", 76))
	}
}

func extractFields(st *ast.StructType, comments map[string]string) []FieldMetadata {
	var metas []FieldMetadata

	tagRegex := regexp.MustCompile(`json:"([^",]+)`)

	for _, field := range st.Fields.List {
		if len(field.Names) == 0 {
			continue
		}
		fieldName := field.Names[0].Name
		comment := comments[fieldName]

		var jsonKey string
		if field.Tag != nil {
			matches := tagRegex.FindStringSubmatch(field.Tag.Value)
			if len(matches) > 1 {
				jsonKey = matches[1]
			}
		}
		if jsonKey == "" || jsonKey == "-" {
			continue
		}

		// Skip system fields handled directly by PocketBase
		if jsonKey == "id" || jsonKey == "createdAt" || jsonKey == "updatedAt" || jsonKey == "created" || jsonKey == "updated" {
			continue
		}

		goType := exprToString(field.Type)

		// Skip nested entity slices (e.g. Transactions []InvestmentTransaction)
		if strings.HasPrefix(goType, "[]") {
			continue
		}

		hasOmitempty := field.Tag != nil && strings.Contains(field.Tag.Value, "omitempty")
		isPointer := strings.HasPrefix(goType, "*")
		isRequired := !isPointer && !hasOmitempty

		// Explicit business-critical required fields
		switch jsonKey {
		case "name", "bankName", "assetId", "loanId", "type", "currency", "date",
			"units", "price", "amount", "baseSalary", "creditLimit", "totalAmount",
			"interestRate", "emiAmount", "emiTenure", "startMonthYear",
			"totalAssets", "totalLiabilities", "netWorth":
			isRequired = true
		case "ticker", "realizedPL", "note", "bonuses", "statementGenDate",
			"paymentPeriod", "estimatedBalance", "actualBalance", "currentPrice", "investmentPL":
			isRequired = false
		}

		meta := FieldMetadata{
			Name:        jsonKey,
			Presentable: jsonKey == "name" || jsonKey == "bankName",
			Required:    isRequired,
		}

		// Type determination
		switch {
		case jsonKey == "assetId":
			meta.Type = "relation"
			meta.RelationCol = "wm_investments"
			meta.Required = true

		case jsonKey == "loanId":
			meta.Type = "relation"
			meta.RelationCol = "wm_loans"
			meta.Required = true

		case strings.Contains(comment, "|"):
			// Parse enum values from comment (e.g. `"MUTUAL_FUND" | "STOCK" | "US_STOCK"`)
			meta.Type = "select"
			parts := strings.Split(comment, "|")
			for _, p := range parts {
				clean := strings.Trim(strings.TrimSpace(p), `"' `)
				if clean != "" {
					meta.SelectOpts = append(meta.SelectOpts, clean)
				}
			}

		case goType == "float64" || goType == "int" || goType == "*int" || goType == "*float64":
			meta.Type = "number"
			if jsonKey == "statementGenDate" {
				minVal := 1
				maxVal := 31
				meta.Min = &minVal
				meta.Max = &maxVal
			} else if jsonKey == "paymentPeriod" {
				minVal := 1
				maxVal := 60
				meta.Min = &minVal
				meta.Max = &maxVal
			}

		case jsonKey == "date":
			meta.Type = "date"

		default:
			meta.Type = "text"
		}

		metas = append(metas, meta)
	}

	return metas
}

func buildClassicSchema(fields []FieldMetadata, cascadeDelete bool) []PBField {
	var schema []PBField

	for i, f := range fields {
		fID := fmt.Sprintf("fld_%s_%d", f.Name, i+1)
		if len(fID) > 15 {
			fID = fID[:15]
		}

		opts := make(map[string]any)

		switch f.Type {
		case "text":
			opts["min"] = nil
			opts["max"] = nil
			opts["pattern"] = ""
		case "number":
			opts["min"] = f.Min
			opts["max"] = f.Max
			opts["noDecimal"] = false
		case "select":
			opts["values"] = f.SelectOpts
			opts["maxSelect"] = 1
		case "relation":
			targetID := collectionIDs[f.RelationCol]
			if targetID == "" {
				targetID = f.RelationCol
			}
			opts["collectionId"] = targetID
			opts["cascadeDelete"] = cascadeDelete
			opts["minSelect"] = nil
			opts["maxSelect"] = 1
			opts["displayFields"] = []string{"name", "bankName"}
		case "date":
			opts["min"] = ""
			opts["max"] = ""
		}

		schema = append(schema, PBField{
			ID:          fID,
			Name:        f.Name,
			Type:        f.Type,
			System:      false,
			Required:    f.Required,
			Presentable: f.Presentable,
			Unique:      f.Unique,
			Options:     opts,
		})
	}

	return schema
}

func buildV23Fields(fields []FieldMetadata, cascadeDelete bool) []PBFieldV23 {
	// Standard v0.23 system fields
	fList := []PBFieldV23{
		{
			ID:                  "text3208210256",
			Name:                "id",
			Type:                "text",
			System:              true,
			Required:            true,
			Presentable:         false,
			PrimaryKey:          true,
			Min:                 intPtr(15),
			Max:                 intPtr(15),
			Pattern:             "^[a-z0-9]+$",
			AutogeneratePattern: "[a-z0-9]{15}",
		},
	}

	for i, f := range fields {
		fID := fmt.Sprintf("field_%s_%d", f.Name, i+1)
		fieldItem := PBFieldV23{
			ID:          fID,
			Name:        f.Name,
			Type:        f.Type,
			System:      false,
			Required:    f.Required,
			Presentable: f.Presentable,
			Min:         f.Min,
			Max:         f.Max,
		}

		switch f.Type {
		case "select":
			fieldItem.Values = f.SelectOpts
			fieldItem.MaxSelect = intPtr(1)
		case "relation":
			targetID := collectionIDs[f.RelationCol]
			if targetID == "" {
				targetID = f.RelationCol
			}
			fieldItem.CollectionID = targetID
			fieldItem.CascadeDelete = cascadeDelete
			fieldItem.MaxSelect = intPtr(1)
		}

		fList = append(fList, fieldItem)
	}

	// Append created and updated autodate fields
	fList = append(fList,
		PBFieldV23{
			ID:          "autodate2990389176",
			Name:        "created",
			Type:        "autodate",
			System:      false,
			OnCreate:    true,
			OnUpdate:    false,
			Presentable: false,
		},
		PBFieldV23{
			ID:          "autodate3332085495",
			Name:        "updated",
			Type:        "autodate",
			System:      false,
			OnCreate:    true,
			OnUpdate:    true,
			Presentable: false,
		},
	)

	return fList
}

func buildIndexes(colName string) []string {
	switch colName {
	case "wm_investment_transactions":
		return []string{
			"CREATE INDEX `idx_inv_tx_asset` ON `wm_investment_transactions` (`assetId`)",
			"CREATE INDEX `idx_inv_tx_date` ON `wm_investment_transactions` (`date`)",
		}
	case "wm_loan_transactions":
		return []string{
			"CREATE INDEX `idx_loan_tx_loan` ON `wm_loan_transactions` (`loanId`)",
			"CREATE INDEX `idx_loan_tx_date` ON `wm_loan_transactions` (`date`)",
		}
	case "wm_investments":
		return []string{
			"CREATE INDEX `idx_inv_ticker` ON `wm_investments` (`ticker`)",
		}
	case "wm_snapshots":
		return []string{
			"CREATE UNIQUE INDEX `idx_snapshot_date` ON `wm_snapshots` (`date`)",
		}
	default:
		return []string{}
	}
}

func exprToString(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + exprToString(t.X)
	case *ast.ArrayType:
		return "[]" + exprToString(t.Elt)
	case *ast.SelectorExpr:
		return exprToString(t.X) + "." + t.Sel.Name
	default:
		return ""
	}
}

func intPtr(v int) *int {
	return &v
}
