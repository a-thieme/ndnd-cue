// Application policy: which semantic context applies to which NDN data name.
// Full-length match only; "_" matches one component. Use %5F for a literal underscore.
rules: [
	{data_name: "/a/command", context: "/semantic-context/robots/v=1"},
	{data_name: "/sim/drones/_/dispatch", context: "/semantic-context/drones/v=1"},
]
