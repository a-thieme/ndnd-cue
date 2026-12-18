// Application policy: data name -> semantic context + message definition.
// Full-length match only; each "_" matches one component (producer or sequence).
let ctx = "/semantic-context/robot-factory-floor/v=1"
rules: [
	{data_name: "/sim/robots/_/task/_", context: ctx, message: "#Task"},
	{data_name: "/sim/robots/_/result/_", context: ctx, message: "#Reply"},
	{data_name: "/sim/robots/_/peer/_", context: ctx, message: "#PeerMessage"},
	{data_name: "/sim/robots/_/nack/_", context: ctx, message: "#Nack"},
]
