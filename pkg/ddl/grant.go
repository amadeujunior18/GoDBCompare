package ddl

import "godbcompare/pkg/schema"

func grantAddDDL(g *schema.Grant) string {
	if g.Privilege == "MEMBER OF" {
		clause := "GRANT " + quoteIdent(g.ObjectName) + " TO " + grantPrincipal(g)
		if g.WithGrantOption {
			clause += " WITH ADMIN OPTION"
		}
		return clause + ";"
	}

	priv := g.Privilege
	if g.FieldName != "" && (g.Privilege == "UPDATE" || g.Privilege == "REFERENCES") {
		priv += " (" + quoteIdent(g.FieldName) + ")"
	}

	clause := "GRANT " + priv + " ON " + grantTarget(g) + " TO " + grantPrincipal(g)
	if g.WithGrantOption {
		clause += " WITH GRANT OPTION"
	}
	return clause + ";"
}

func grantRevokeDDL(g *schema.Grant) string {
	if g.Privilege == "MEMBER OF" {
		return "REVOKE " + quoteIdent(g.ObjectName) + " FROM " + grantPrincipal(g) + ";"
	}

	priv := g.Privilege
	if g.FieldName != "" && (g.Privilege == "UPDATE" || g.Privilege == "REFERENCES") {
		priv += " (" + quoteIdent(g.FieldName) + ")"
	}

	return "REVOKE " + priv + " ON " + grantTarget(g) + " FROM " + grantPrincipal(g) + ";"
}

func grantTarget(g *schema.Grant) string {
	if g.Privilege == "EXECUTE" || g.ObjectType == schema.ObjTypeProcedure {
		return "PROCEDURE " + quoteIdent(g.ObjectName)
	}
	return quoteIdent(g.ObjectName)
}

func grantPrincipal(g *schema.Grant) string {
	switch g.UserType {
	case schema.ObjTypeProcedure:
		return "PROCEDURE " + quoteIdent(g.UserOrRole)
	case schema.ObjTypeTrigger:
		return "TRIGGER " + quoteIdent(g.UserOrRole)
	case schema.ObjTypeView:
		return "VIEW " + quoteIdent(g.UserOrRole)
	default:
		return quoteIdent(g.UserOrRole)
	}
}
