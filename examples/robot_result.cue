// main 0e8d152a:pipeline/platforms/warehouse/agent_policy.py, scout.py, manipulator.py, pipeline/episode.py.

name: "/semantic-context/robot-results/v=1"

#Payload: {
	ok!:      bool
	robot_id!: string
	skill!:   string
	detail!:  string
	tool_result?: _
	llm_steps?:            number
	protocol_faults?:      number
	fault_kinds?:          [...string]
	provenance?:           string
	model_latency_seconds?: number
	token_usage?:          {[string]: number}
	transcript?:           [...string]
}
