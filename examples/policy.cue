// Application policy: which semantic context applies to which NDN data name.
// Full-length match only; "_" matches one component. Use %5F for a literal underscore.
rules: [
	{data_name: "/a/command", context: "/semantic-context/robot-tasks/v=1"},
	{data_name: "/sim/robots/_/task", context: "/semantic-context/robot-tasks/v=1"},
	{data_name: "/sim/drones/_/dispatch", context: "/semantic-context/drones/v=1"},
	{data_name: "/sim/robots/_/result", context: "/semantic-context/robot-results/v=1"},
	{data_name: "/sim/robots/_/peer", context: "/semantic-context/peer-messages/v=1"},
	{data_name: "/sim/drones/_/report", context: "/semantic-context/drone-reports/v=1"},
	{data_name: "/sim/drone-coordinator/airlift-request", context: "/semantic-context/airlift-requests/v=1"},
	{data_name: "/sim/drone-coordinator/airlift-task", context: "/semantic-context/airlift-tasks/v=1"},
]
