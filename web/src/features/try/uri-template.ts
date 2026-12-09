/**
 * RFC 6570 URI template expansion for resource templates, levels 1 to 3 plus the prefix (`:n`)
 * modifier. The explode (`*`) modifier is ignored, and empty values are left out.
 */

/** Expansion rules of one operator. */
type OperatorRule = {
  /** Text before the first expanded value. */
  first: string;
  /** Text between expanded values. */
  separator: string;
  /** True when each value is written as `name=value`. */
  named: boolean;
  /** True when reserved characters stay unencoded. */
  reserved: boolean;
  /** True for form-style query operators, whose variables the form marks optional. */
  query?: boolean;
};

/** One variable of an expression. */
type Variable = {
  /** Variable name without modifiers. */
  name: string;
  /** Maximum length in code points from a `:n` modifier. */
  prefix?: number;
};

/** Expansion rules by operator character; the empty key is simple expansion. */
const OPERATORS: Record<string, OperatorRule> = {
  "": { first: "", separator: ",", named: false, reserved: false },
  "+": { first: "", separator: ",", named: false, reserved: true },
  "#": { first: "#", separator: ",", named: false, reserved: true },
  ".": { first: ".", separator: ".", named: false, reserved: false },
  "/": { first: "/", separator: "/", named: false, reserved: false },
  ";": { first: ";", separator: ";", named: true, reserved: false },
  "?": { first: "?", separator: "&", named: true, reserved: false, query: true },
  "&": { first: "&", separator: "&", named: true, reserved: false, query: true },
};

/** Matches one template expression and captures its body. */
const EXPRESSION = /\{([^}]*)\}/g;

/** Splits one expression body into its operator and variables. */
function parseExpression(body: string): { rule: OperatorRule; variables: Variable[] } {
  /** Operator character, or empty for simple expansion. */
  const operator = body.charAt(0) in OPERATORS && body.charAt(0) !== "" ? body.charAt(0) : "";
  /** Rule of the operator. */
  const rule = OPERATORS[operator] ?? (OPERATORS[""] as OperatorRule);
  /** Variables with their prefix lengths. */
  const variables = body
    .slice(operator.length)
    .split(",")
    .map((spec): Variable => {
      /** Name and prefix length of a `name:n` spec. */
      const prefixed = /^(.*):(\d+)$/.exec(spec.trim());
      return prefixed
        ? { name: prefixed[1] ?? "", prefix: Number(prefixed[2]) }
        : { name: spec.trim().replace(/\*$/, "") };
    })
    .filter((variable) => variable.name !== "");
  return { rule, variables };
}

/** Encodes one value; unreserved-only encoding also escapes `!'()*`. */
function encode(value: string, reserved: boolean): string {
  return reserved
    ? encodeURI(value)
    : encodeURIComponent(value).replace(
        /[!'()*]/g,
        (char) => `%${char.charCodeAt(0).toString(16).toUpperCase()}`,
      );
}

/**
 * Returns the unique variables of a template in order of appearance. A variable is required unless
 * it appears only in `?` or `&` expressions.
 */
export function templateVariables(template: string): { name: string; required: boolean }[] {
  /** Variables seen so far, in order. */
  const found: { name: string; required: boolean }[] = [];
  for (const match of template.matchAll(EXPRESSION)) {
    /** Operator rule and variables of the expression. */
    const { rule, variables } = parseExpression(match[1] ?? "");
    for (const { name } of variables) {
      /** Earlier entry of the same variable. */
      const seen = found.find((entry) => entry.name === name);
      if (seen) {
        seen.required ||= !rule.query;
      } else {
        found.push({ name, required: !rule.query });
      }
    }
  }
  return found;
}

/** Expands a template with the values; variables without a value or with an empty value are left out. */
export function expandTemplate(template: string, values: Record<string, string>): string {
  return template.replace(EXPRESSION, (_match, body: string) => {
    /** Operator rule and variables of the expression. */
    const { rule, variables } = parseExpression(body);
    /** Expanded values. */
    const parts = variables
      .filter(({ name }) => (values[name] ?? "") !== "")
      .map(({ name, prefix }) => {
        /** Value, cut to the prefix length in code points. */
        const value =
          prefix === undefined
            ? (values[name] as string)
            : [...(values[name] as string)].slice(0, prefix).join("");
        return `${rule.named ? `${name}=` : ""}${encode(value, rule.reserved)}`;
      });
    return parts.length === 0 ? "" : rule.first + parts.join(rule.separator);
  });
}
