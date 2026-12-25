package ddl

import "godbcompare/pkg/schema"

func exceptionCreateOrAlterDDL(e *schema.Exception) string {
	return "CREATE OR ALTER EXCEPTION " + quoteIdent(e.Name) + " " + sqlLiteral(e.Message) + ";"
}

func exceptionDropDDL(name string) string {
	return "DROP EXCEPTION " + quoteIdent(name) + ";"
}
