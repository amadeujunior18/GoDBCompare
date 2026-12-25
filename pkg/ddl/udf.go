package ddl

import (
	"fmt"
	"strings"

	"godbcompare/pkg/schema"
)

func udfCreateDDL(u *schema.UDF) string {
	var b strings.Builder
	b.WriteString("DECLARE EXTERNAL FUNCTION " + quoteIdent(u.Name))

	var inputClauses []string
	var returnArg *schema.UDFArgument
	for i := range u.Arguments {
		arg := &u.Arguments[i]
		if u.ReturnArgument == 0 && arg.Position == 0 {
			returnArg = arg
			continue
		}
		inputClauses = append(inputClauses, renderUDFInputArg(arg))
	}

	if len(inputClauses) > 0 {
		b.WriteString("\n  " + strings.Join(inputClauses, ",\n  "))
	}

	b.WriteString("\n")
	if u.ReturnArgument > 0 {
		b.WriteString(fmt.Sprintf("RETURNS PARAMETER %d", u.ReturnArgument))
	} else if returnArg != nil {
		b.WriteString("RETURNS " + renderUDFReturnArg(returnArg))
	}

	b.WriteString("\nENTRY_POINT " + sqlLiteral(u.EntryPoint) +
		" MODULE_NAME " + sqlLiteral(u.ModuleName) + ";")
	return b.String()
}

func udfDropDDL(name string) string {
	return "DROP EXTERNAL FUNCTION " + quoteIdent(name) + ";"
}

func renderUDFInputArg(a *schema.UDFArgument) string {
	if a.FieldType == schema.FieldTypeBlob {
		return "BLOB"
	}
	base := renderType(udfArgTypeParams(a))
	switch a.Mechanism {
	case 0:
		return base + " BY VALUE"
	case 2, -2:
		return base + " BY DESCRIPTOR"
	case 5:
		return base + " NULL"
	default:
		return base
	}
}

func renderUDFReturnArg(a *schema.UDFArgument) string {
	if a.FieldType == schema.FieldTypeBlob {
		return "BLOB"
	}
	base := renderType(udfArgTypeParams(a))
	freeIt := a.Mechanism < 0
	mech := a.Mechanism
	if mech < 0 {
		mech = -mech
	}

	switch mech {
	case 0:
		base += " BY VALUE"
	case 2:
		base += " BY DESCRIPTOR"
	}
	if freeIt {
		base += " FREE_IT"
	}
	return base
}
