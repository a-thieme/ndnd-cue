// Application policy: data name -> semantic context + message definition.
// Full-length match only; "_" matches exactly one component; "%5F" is a literal underscore.
// Task and result rules are per robot because the recipient/sender role decides which skills are
// meaningful; peer and nack rules are role-independent.
let ctx = "/semantic-context/robot-factory-floor/v=1"
rules: [
	{data_name: "/sim/robots/team1%5Fcarrier/task", context: ctx, message: "#CarrierTask"},
	{data_name: "/sim/robots/team2%5Fcarrier/task", context: ctx, message: "#CarrierTask"},
	{data_name: "/sim/robots/team1%5Fobserver/task", context: ctx, message: "#ObserverTask"},
	{data_name: "/sim/robots/team2%5Fobserver/task", context: ctx, message: "#ObserverTask"},
	{data_name: "/sim/robots/arm/task", context: ctx, message: "#ArmTask"},
	{data_name: "/sim/robots/team1%5Fcarrier/result", context: ctx, message: "#CarrierResult"},
	{data_name: "/sim/robots/team2%5Fcarrier/result", context: ctx, message: "#CarrierResult"},
	{data_name: "/sim/robots/team1%5Fobserver/result", context: ctx, message: "#ObserverResult"},
	{data_name: "/sim/robots/team2%5Fobserver/result", context: ctx, message: "#ObserverResult"},
	{data_name: "/sim/robots/arm/result", context: ctx, message: "#ArmResult"},
	{data_name: "/sim/robots/_/peer", context: ctx, message: "#PeerMessage"},
	{data_name: "/sim/robots/_/nack", context: ctx, message: "#Nack"},
]
