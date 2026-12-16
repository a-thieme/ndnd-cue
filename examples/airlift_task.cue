// drone d076fff8:pipeline/platforms/warehouse/coordinator.py:554-557,945-988; missions.py:243-254; platforms/aerial/fleet_agents.py:258-316.

name: "/semantic-context/airlift-tasks/v=1"

#Position: [number, number, number]

#Order: {
	bin_id!: string
	slot!:   string
	to!:     string
}

#Teammate: {
	agent_id!:  string
	objective!: string
}

#Report: {
	task_id!:  string
	agent_id!: string
	revision!: number
	ok!:       bool | null
	detail!:   string | null
	tool_result?: _
}

#Operation: {
	mission_id!:  string
	command!:     string
	revision!:    number & >=0
	order!:       #Order | null
	destination!: string
	teammates!:   [...#Teammate]
	reports!:     [...#Report]
}

#Handoff: {
	place!:    string
	position!: #Position | null
	approach!: #Position | null
}

#Payload: {
	task_id!:  string
	skill!:    "airlift_bin"
	subtask!:  string & !=""
	previous_failure?: string
	operation!: #Operation
	handoff!:   #Handoff
	deliver_to!: string | null
}
