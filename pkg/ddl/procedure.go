package ddl

import (
	"strings"

	"godbcompare/pkg/schema"
)

func procedureDDL(p *schema.Procedure) string {
	var b strings.Builder
	writeProcedureHeader(&b, p)
	b.WriteString("\nAS\n")
	b.WriteString(p.Source)
	b.WriteString(";")
	return b.String()
}

// ProcedureStubDDL renders a CREATE OR ALTER PROCEDURE statement with the full
// input/output parameter signature and a minimal valid no-op body. pkg/apply
// uses stubs to break mutual/circular procedure dependencies and in-use
// parameter signature transitions before applying full procedure bodies.
func ProcedureStubDDL(p *schema.Procedure) string {
	var b strings.Builder
	writeProcedureHeader(&b, p)
	b.WriteString("\nAS\nBEGIN\n")
	if len(p.OutputParams) > 0 {
		b.WriteString("  SUSPEND;\n")
	} else {
		b.WriteString("  EXIT;\n")
	}
	b.WriteString("END;")
	return b.String()
}

func writeProcedureHeader(b *strings.Builder, p *schema.Procedure) {
	b.WriteString("CREATE OR ALTER PROCEDURE " + quoteIdent(p.Name))
	if len(p.InputParams) > 0 {
		b.WriteString(" (\n")
		writeParamList(b, p.InputParams)
		b.WriteString(")")
	}
	if len(p.OutputParams) > 0 {
		b.WriteString("\nRETURNS (\n")
		writeParamList(b, p.OutputParams)
		b.WriteString(")")
	}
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
