package ddl

import "godbcompare/pkg/schema"

// generatorDDL renders CREATE GENERATOR only — per policy this tool never
// alters the value of an existing generator, so there is no SET GENERATOR.
func generatorDDL(g *schema.Generator) string {
	return "CREATE GENERATOR " + quoteIdent(g.Name) + ";"
}
