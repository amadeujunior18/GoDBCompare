package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

func procedureDDL(p *schema.Procedure) string {
	var b strings.Builder
	b.WriteString("CREATE OR ALTER PROCEDURE " + quoteIdent(p.Name))
	if len(p.InputParams) > 0 {
		b.WriteString(" (\n")
		writeParamList(&b, p.InputParams)
		b.WriteString(")")
	}
	if len(p.OutputParams) > 0 {
		b.WriteString("\nRETURNS (\n")
		writeParamList(&b, p.OutputParams)
		b.WriteString(")")
	}
	// Unlike RDB$TRIGGER_SOURCE (which includes a leading "AS"),
	// RDB$PROCEDURE_SOURCE stores only the body starting at "BEGIN" —
	// confirmed against a live Firebird 2.5 instance.
	b.WriteString("\nAS\n")
	b.WriteString(p.Source)
	b.WriteString(";")
	return b.String()
}

func writeParamList(b *strings.Builder, params []schema.Parameter) {
	for i, p := range params {
		b.WriteString("  " + quoteIdent(p.Name) + " " + renderType(parameterTypeParams(&p)))
		if i < len(params)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
}

func procedureDropDDL(name string) string {
	return "DROP PROCEDURE " + quoteIdent(name) + ";"
}
