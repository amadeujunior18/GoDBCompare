package ddl

import "godbcompare/pkg/schema"

func roleCreateDDL(r *schema.Role) string {
	return "CREATE ROLE " + quoteIdent(r.Name) + ";"
}

func roleDropDDL(name string) string {
	return "DROP ROLE " + quoteIdent(name) + ";"
}
