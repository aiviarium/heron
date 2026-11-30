package types

import "strings"

// transportAnnotations maps the annotations std/http, std/proto,
// std/jsonrpc, std/sparrow, std/ws and std/apis declared before their 2.0,
// which bound a contract to a transport, to what a binding writes in their
// place. A key is the annotation's name, or its package and name.
var transportAnnotations = map[string]string{
	"http":             "write the route as an entry of an http.binding, as get_note = get(\"/notes/:id\")",
	"path":             "place the parameter in its http.binding entry, as id = path()",
	"query":            "place the parameter in its http.binding entry, as q = query()",
	"header":           "place the parameter in its http.binding entry, as tenant = header(\"Tenant\")",
	"body":             "place the parameter in its http.binding entry, as note = body()",
	"proto":            "bind the service with a proto.service, as parcels_grpc: proto.service(parcels, \"acme.parcels.v1\")",
	"field":            "number it in a proto.service, as field(Parcel.id, 1), or place a parameter, as id = field(1)",
	"metadata":         "place the parameter in its proto.service entry, as tenant = metadata(\"tenant\")",
	"proto.reserved":   "write reserved(Type, 4) in a proto.service",
	"proto.status":     "write code(Error, NOT_FOUND) in a proto.service",
	"jsonrpc":          "bind the service with a jsonrpc.binding, as parcels_rpc: jsonrpc.binding(parcels)",
	"params":           "place the parameter in its jsonrpc.binding entry, as p = params()",
	"jsonrpc.code":     "write code(Error, -32004) in a jsonrpc.binding",
	"sparrow":          "bind the service in a sparrow.facet, as service(parcels) { … }",
	"tag":              "a sparrow.facet tags members in the order written, so leave it out and keep a dropped member's slot with removed(…)",
	"sigil":            "write sigil({node}) in a sparrow.facet for an error; an enum value's sigil follows the order written",
	"sparrow.id":       "a sparrow.facet numbers types in the order written, so leave it out; a sparrow.interface writes {node} = struct(64)",
	"sparse":           "write sparse({node}) in a sparrow.facet",
	"retired":          "keep what a later version dropped in its slot with removed(…) in a sparrow.facet",
	"sparrow.reserved": "keep a dropped field's slot with removed(…) in {node} = struct { … } of a sparrow.facet",
	"sparrow.status":   "write code({node}, not_found) in a sparrow.facet",
	"sparrow.sigil":    "write sigil({node}) in a sparrow.facet for an error; an enum value's sigil follows the order written",
	"sparrow.tag":      "a sparrow.facet tags members in the order written, so leave it out and keep a dropped member's slot with removed(…)",
	"ws":               "bind the service with a ws.socket, as notes_ws: ws.socket(notes, path = \"/ws\")",
	"server":           "write server(\"https://…\") in a binding",
	"apis.server":      "write server(\"https://…\") in a binding",
	"http.path":        "place the parameter in its http.binding entry, as id = path()",
	"http.query":       "place the parameter in its http.binding entry, as q = query()",
	"http.header":      "place the parameter in its http.binding entry, as tenant = header(\"Tenant\")",
	"http.body":        "place the parameter in its http.binding entry, as note = body()",
	"proto.field":      "number it in a proto.service, as field(Parcel.id, 1), or place a parameter, as id = field(1)",
	"proto.metadata":   "place the parameter in its proto.service entry, as tenant = metadata(\"tenant\")",
	"jsonrpc.params":   "place the parameter in its jsonrpc.binding entry, as p = params()",
	"sparrow.sparse":   "write sparse({node}) in a sparrow.facet",
	"sparrow.retired":  "keep what a later version dropped in its slot with removed(…) in a sparrow.facet",
	"json.keys":        "write json.keys(camel) in the binding or format",
	"json.key":         "write json.key(Type.member, \"name\") in the binding or format",
	"keys":             "write json.keys(camel) in the binding or format",
}

// TransportAnnotation names what a binding writes in place of an
// annotation that bound a contract to a transport, or "" when segs isn't
// one.
func TransportAnnotation(segs []string) string { return TransportAnnotationOn(segs, "") }

// TransportAnnotationOn is TransportAnnotation for an annotation on the
// node named node, as Note or Note.title, which the statement it suggests
// names; Type where it's "".
func TransportAnnotationOn(segs []string, node string) string {
	key := segs[0]
	if len(segs) > 1 {
		key = segs[len(segs)-2] + "." + segs[len(segs)-1]
	}
	if node == "" {
		node = "Type"
	}
	return strings.ReplaceAll(transportAnnotations[key], "{node}", node)
}
