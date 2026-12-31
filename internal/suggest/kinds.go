package suggest

import (
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// The kinds of nodes below are those of all five languages together. The
// grammars rarely use the same name for different things, and the handlers tell
// those apart.

var closures = kinds(`function_declaration method_declaration func_literal
	function_definition lambda
	function_expression generator_function generator_function_declaration arrow_function method_definition
	constructor_declaration compact_constructor_declaration lambda_expression
	anonymous_function lambda_literal secondary_constructor`)

// blocks are the nodes whose children are statements.
var blocks = kinds(`block statement_list statement_block constructor_body switch_block_statement_group`)

// ignored are the nodes without variables in them.
var ignored = kinds(`type type_annotation type_arguments type_parameters user_type nullable_type function_type
	field_identifier property_identifier package_identifier label label_name modifiers marker_annotation annotation
	string_start string_end escape_sequence comment`)

// decisions are the nodes that count for the complexity in every language that
// has them. See reader.complexity for the others.
var decisions = map[string]map[string]bool{
	"go": kinds(`if_statement for_statement expression_case type_case communication_case && ||`),
	"python": kinds(`if_statement elif_clause for_statement while_statement except_clause conditional_expression boolean_operator
		for_in_clause match_statement case_clause`),
	"javascript": kinds(`if_statement for_statement for_in_statement for_of_statement while_statement do_statement switch_case
		catch_clause ternary_expression conditional_expression`),
	"kotlin": kinds(`if_expression for_statement while_statement do_while_statement catch_block && || ?:`),
	"java": kinds(`if_statement for_statement enhanced_for_statement while_statement do_statement catch_clause ternary_expression
		&& ||`),
}

func kinds(names string) map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Fields(names) {
		set[name] = true
	}
	return set
}

type handler func(*reader, *sitter.Node)

// handlers read the kinds of nodes that need more than a look at their
// children. init sets them, because they refer back to reader.visit.
var handlers, loopVariables map[string]handler

func init() {
	handlers = map[string]handler{}
	addHandlers(jumpHandlers)
	addHandlers(nameHandlers)
	addHandlers(assignmentHandlers)
	loopVariables = map[string]handler{
		"for_in_statement": (*reader).visitForIn, "enhanced_for_statement": (*reader).visitForEach, "for_statement": (*reader).visitFor,
	}
}

func addHandlers(list func() map[string]handler) {
	for names, h := range list() {
		for _, name := range strings.Fields(names) {
			handlers[name] = h
		}
	}
}

// jumpHandlers are for the code that decides what runs.
func jumpHandlers() map[string]handler {
	return map[string]handler{
		"for_statement for_in_statement enhanced_for_statement while_statement do_statement do_while_statement": (*reader).visitLoop,
		`expression_switch_statement type_switch_statement select_statement switch_statement
			switch_expression`: (*reader).visitSwitch,
		"switch_case switch_default": (*reader).visitCase,
		"switch_rule":                (*reader).visitRule,
		"if_statement elif_clause else_clause try_statement try_with_resources_statement": (*reader).visitBranches,
		"if_expression when_expression try_expression":                                    (*reader).visitKotlinBranches,
		"return_statement return_expression":                                              (*reader).visitReturn,
		"continue_statement":                                                              (*reader).visitContinue,
		"break_statement":                                                                 (*reader).visitBreak,
		"defer_statement":                                                                 (*reader).visitDefer,
		"binary_expression boolean_operator":                                              (*reader).visitBinary,
		"ternary_expression conditional_expression":                                       (*reader).visitTernary,

		`goto_statement labeled_statement labeled_expression yield yield_expression yield_statement
			explicit_constructor_invocation type_declaration`: (*reader).visitUnmovable,
		`class_declaration class_definition record_declaration interface_declaration enum_declaration
			type_spec type_alias`: (*reader).visitType,
		"type_identifier":                     (*reader).visitTypeName,
		"for_clause":                          (*reader).visitParts,
		"global_statement nonlocal_statement": (*reader).visitUnfit,
	}
}

func nameHandlers() map[string]handler {
	return map[string]handler{
		"identifier shorthand_property_identifier": (*reader).visitName,
		"string_literal multiline_string_literal":  (*reader).visitString,
		"keyword_argument pair_pattern":            only("value"),
		"attribute field_access":                   only("object"),
		"method_invocation":                        only("object", "arguments"),
		"navigation_expression":                    (*reader).visitNavigation,
		"value_argument":                           (*reader).visitValueArgument,
		"keyed_element":                            (*reader).visitKeyedElement,
		"call_expression":                          (*reader).visitCall,
	}
}

func assignmentHandlers() map[string]handler {
	return map[string]handler{
		"short_var_declaration var_spec const_spec variable_declarator resource property_declaration": (*reader).visitDeclaration,
		"variable_declaration": (*reader).visitVariables,
		`parameter_declaration variadic_parameter_declaration required_parameter optional_parameter formal_parameter
			catch_formal_parameter parameter`: (*reader).visitDeclaredParameter,
		"spread_parameter":    (*reader).visitSpreadParameter,
		"inferred_parameters": (*reader).visitParameters,
		`assignment_statement assignment augmented_assignment assignment_expression augmented_assignment_expression
			named_expression receive_statement range_clause`: (*reader).visitAssignment,
		"inc_statement dec_statement update_expression unary_expression": (*reader).visitIncrement,
		"for_in_clause":                         (*reader).visitForClause,
		"as_pattern_target":                     (*reader).declareTarget,
		"case_pattern":                          (*reader).visitCasePattern,
		"instanceof_expression":                 (*reader).visitInstanceof,
		"type_pattern record_pattern_component": (*reader).visitTypePattern,
		"catch_clause":                          (*reader).visitCatch,
		"catch_block":                           (*reader).visitKotlinCatch,
		"list_comprehension dictionary_comprehension dict_comprehension set_comprehension generator_expression": (*reader).visitComprehension,
		"import_statement import_from_statement": (*reader).visitImport,
	}
}

// only returns a handler that reads the children with one of the fields.
func only(fields ...string) handler {
	return func(r *reader, node *sitter.Node) {
		for _, field := range fields {
			r.visitAll(childrenByField(node, field))
		}
	}
}

// complexity returns what a node adds to the complexity of a function. It counts
// like the parser of each language, which works on the whole function.
func (r *reader) complexity(node *sitter.Node, kind string) int {
	counts := decisions[r.language][kind]
	switch kind {
	case "switch_block_statement_group", "switch_rule":
		counts = r.isSwitchPath(node)
	case "when_entry":
		counts = !hasToken(node, "else")
	case "if_clause": // In Python, of a comprehension. A case with one counts already
		parent := node.Parent()
		counts = parent == nil || parent.Kind() != "case_clause"
	case "binary_expression", "augmented_assignment_expression":
		counts = r.language == "javascript" && hasToken(node, "&&", "||", "??", "&&=", "||=", "??=")
	}
	if counts {
		return 1
	}
	return 0
}

// isSwitchPath reports whether a branch of a Java switch adds a path. A default
// branch doesn't, and neither does a label without code.
func (r *reader) isSwitchPath(branch *sitter.Node) bool {
	hasCode := false
	for _, child := range namedChildren(branch) {
		if child.Kind() != "switch_label" {
			hasCode = true
		} else if strings.HasSuffix(strings.TrimSpace(r.text(child)), "default") {
			return false
		}
	}
	return hasCode
}
