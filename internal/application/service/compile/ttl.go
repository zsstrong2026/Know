package compile

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// exportTTL 把已发布资产的 Schema 与实例导出为 RDF Turtle。
func (s *Service) exportTTL(ctx context.Context, asset *types.CompileAsset) (*types.CompileExportResult, error) {
	revision, entities, relations, err := s.loadPublishedSnapshots(ctx, asset)
	if err != nil {
		return nil, err
	}
	schema, err := s.loadAssetSchemaOptional(ctx, asset)
	if err != nil {
		return nil, err
	}
	data := buildCompileTurtle(asset, revision.Version, schema, entities, relations)
	return &types.CompileExportResult{
		Filename:    fmt.Sprintf("compile-asset-v%d.ttl", revision.Version),
		ContentType: "text/turtle; charset=utf-8",
		Data:        []byte(data),
	}, nil
}

// buildCompileTurtle 生成 Turtle 文本：Schema 映射为类与属性，实体映射为资源，关系映射为三元组。
func buildCompileTurtle(
	asset *types.CompileAsset,
	version int,
	schema *types.CompileSchema,
	entities []*types.CompileEntityRevision,
	relations []*types.CompileRelationRevision,
) string {
	var b strings.Builder
	b.WriteString("@prefix compile: <https://weknora.local/compile/> .\n")
	b.WriteString("@prefix rdf: <http://www.w3.org/1999/02/22-rdf-syntax-ns#> .\n")
	b.WriteString("@prefix rdfs: <http://www.w3.org/2000/01/rdf-schema#> .\n")
	b.WriteString("@prefix xsd: <http://www.w3.org/2001/XMLSchema#> .\n\n")

	// 资产元信息
	fmt.Fprintf(&b, "compile:asset/%s a compile:Asset ;\n", turtleIRI(asset.ID))
	fmt.Fprintf(&b, "    rdfs:label %s ;\n", turtleLiteral(asset.Name))
	fmt.Fprintf(&b, "    compile:version %s .\n\n", turtleLiteral(fmt.Sprintf("%d", version)))

	if schema != nil {
		writeTurtleSchema(&b, schema)
	}
	writeTurtleEntities(&b, entities)
	writeTurtleRelations(&b, relations)
	return b.String()
}

func writeTurtleSchema(b *strings.Builder, schema *types.CompileSchema) {
	for _, obj := range schema.Objects {
		fmt.Fprintf(b, "compile:class/%s a rdfs:Class ;\n", turtleIRI(obj.Name))
		fmt.Fprintf(b, "    rdfs:label %s", turtleLiteral(firstNonEmpty(obj.Label, obj.Name)))
		if obj.Description != "" {
			fmt.Fprintf(b, " ;\n    rdfs:comment %s", turtleLiteral(obj.Description))
		}
		b.WriteString(" .\n\n")
		for _, attr := range obj.Attributes {
			fmt.Fprintf(b, "compile:attr/%s/%s a rdf:Property ;\n", turtleIRI(obj.Name), turtleIRI(attr.Name))
			fmt.Fprintf(b, "    rdfs:domain compile:class/%s ;\n", turtleIRI(obj.Name))
			fmt.Fprintf(b, "    rdfs:range %s ;\n", turtleXSDType(attr.Type))
			fmt.Fprintf(b, "    rdfs:label %s", turtleLiteral(firstNonEmpty(attr.Label, attr.Name)))
			if attr.Required {
				b.WriteString(" ;\n    compile:required true")
			}
			if len(attr.Enum) > 0 {
				fmt.Fprintf(b, " ;\n    compile:enum %s", turtleLiteral(strings.Join(attr.Enum, ",")))
			}
			b.WriteString(" .\n\n")
		}
	}
	for _, rel := range schema.Relations {
		fmt.Fprintf(b, "compile:rel/%s a rdf:Property ;\n", turtleIRI(rel.Name))
		fmt.Fprintf(b, "    rdfs:domain compile:class/%s ;\n", turtleIRI(rel.From))
		fmt.Fprintf(b, "    rdfs:range compile:class/%s ;\n", turtleIRI(rel.To))
		fmt.Fprintf(b, "    rdfs:label %s", turtleLiteral(firstNonEmpty(rel.Label, rel.Name)))
		if rel.Cardinality != "" {
			fmt.Fprintf(b, " ;\n    compile:cardinality %s", turtleLiteral(rel.Cardinality))
		}
		b.WriteString(" .\n\n")
	}
}

func writeTurtleEntities(b *strings.Builder, entities []*types.CompileEntityRevision) {
	sorted := append([]*types.CompileEntityRevision(nil), entities...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StableKey < sorted[j].StableKey })
	for _, e := range sorted {
		if e == nil {
			continue
		}
		fmt.Fprintf(b, "compile:entity/%s a compile:class/%s ;\n", turtleIRI(e.StableKey), turtleIRI(e.EntityType))
		fmt.Fprintf(b, "    rdfs:label %s ;\n", turtleLiteral(firstNonEmpty(e.Label, e.Name)))
		fmt.Fprintf(b, "    compile:stableKey %s", turtleLiteral(e.StableKey))
		writeTurtleProperties(b, decodeStringMap(e.Properties))
		for _, ref := range e.SourceRefs {
			fmt.Fprintf(b, " ;\n    compile:sourceRef %s", turtleLiteral(ref))
		}
		b.WriteString(" .\n\n")
	}
}

func writeTurtleRelations(b *strings.Builder, relations []*types.CompileRelationRevision) {
	sorted := append([]*types.CompileRelationRevision(nil), relations...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].StableKey < sorted[j].StableKey })
	for _, rel := range sorted {
		if rel == nil {
			continue
		}
		fmt.Fprintf(b, "compile:relation/%s a compile:rel/%s ;\n", turtleIRI(rel.StableKey), turtleIRI(rel.RelationType))
		fmt.Fprintf(b, "    rdfs:label %s ;\n", turtleLiteral(firstNonEmpty(rel.Label, rel.Name)))
		fmt.Fprintf(b, "    compile:source compile:entity/%s ;\n", turtleIRI(rel.SourceEntityKey))
		fmt.Fprintf(b, "    compile:target compile:entity/%s", turtleIRI(rel.TargetEntityKey))
		writeTurtleProperties(b, decodeStringMap(rel.Properties))
		for _, ref := range rel.SourceRefs {
			fmt.Fprintf(b, " ;\n    compile:sourceRef %s", turtleLiteral(ref))
		}
		b.WriteString(" .\n\n")
	}
}

// writeTurtleProperties 追加实例属性谓词；属性键排序保证输出稳定。
func writeTurtleProperties(b *strings.Builder, props map[string]interface{}) {
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if k == "" || props[k] == nil {
			continue
		}
		fmt.Fprintf(b, " ;\n    compile:prop/%s %s", turtleIRI(k), turtlePropertyValue(props[k]))
	}
}

func turtlePropertyValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return turtleLiteral(val)
	case bool:
		return fmt.Sprintf(`"%t"^^xsd:boolean`, val)
	case float64:
		return fmt.Sprintf(`"%s"^^xsd:double`, trimFloat(val))
	case int:
		return fmt.Sprintf(`"%d"^^xsd:integer`, val)
	case []interface{}, map[string]interface{}:
		raw, err := json.Marshal(val)
		if err != nil {
			return turtleLiteral(fmt.Sprintf("%v", val))
		}
		return turtleLiteral(string(raw))
	default:
		return turtleLiteral(fmt.Sprintf("%v", val))
	}
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-" {
		return "0"
	}
	return s
}

func turtleXSDType(schemaType string) string {
	switch strings.ToLower(strings.TrimSpace(schemaType)) {
	case "number", "integer", "int", "float", "decimal":
		return "xsd:decimal"
	case "boolean", "bool":
		return "xsd:boolean"
	case "date", "datetime":
		return "xsd:dateTime"
	default:
		return "xsd:string"
	}
}

// turtleIRI 对 IRI 局部名做百分号编码，避免空格、斜杠与非 ASCII 字符破坏 Turtle 语法。
func turtleIRI(local string) string {
	return url.PathEscape(strings.TrimSpace(local))
}

func turtleLiteral(v string) string {
	r := strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"\n", "\\n",
		"\r", "\\r",
		"\t", "\\t",
	)
	return `"` + r.Replace(v) + `"`
}
