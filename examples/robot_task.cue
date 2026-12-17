// main 0e8d152a:pipeline/platforms/warehouse/coordinator.py, scout.py, manipulator.py, mission_types.py, pipeline/reference/baseline.py.

name: "/semantic-context/robot-tasks/v=1"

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

#Position: [number, number, number]
#Pose: [number, number, number, number, number, number, number]
#Size: [number, number, number]

#ReferenceIdentity: {
	description!: string
	entity_id!:   string
}

#BaselineReference: {
	description!: string
	caption?:     string | null
	entity_id!:   string
	pose!:        #Pose
	frame_id!:    string
	size?:        #Size | null
	room?:        string | null
}

#Operation: {
	mission_id!:  string
	command!:     string
	revision!:    number & >=0
	order!:       #Order | null
	destination!: string
	teammates!:   [...#Teammate]
	reports!:     [...#Report]
	camera_zone?:    string
	candidate?:      #Order
	recorded_level_m?: number
	steps?:          [...string]
	on_failure?:     string
}

// Operational objectives carry operation and no primitive-skill fields.
#Operational: {
	task_id!:  string
	skill:     "inspect_stock" | "collect_bin" | "deliver_bin" | "receive_bin"
	subtask!:  string & !=""
	previous_failure?: string
	operation!: #Operation
}

#Primitive:
// observe
{
	task_id!:  string
	skill:     "observe"
	subtask!:  string & !=""
	previous_failure?: string
	tool!: "perceive"
} |
// navigate: execution pose plus optional anchor identity.
{
	task_id!:  string
	skill:     "navigate"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:            "move_base_to"
	execution_pose!: #Pose
	frame_id!:        string
	anchor?:          #ReferenceIdentity
} |
// carry: either a coordinator-selected target or a pick pose.
{
	task_id!:  string
	skill:     "carry"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:  "pick_carry"
	target!: #BaselineReference
} |
{
	task_id!:  string
	skill:     "carry"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:      "pick_carry"
	pick_pose!: #Pose
	frame_id?:  string
} |
// drop: execution pose plus optional carried cargo identity.
{
	task_id!:  string
	skill:     "drop"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:            "drop"
	execution_pose!:  #Pose
	frame_id!:        string
	cargo?:           #ReferenceIdentity
} |
// move_arm_to: execution pose plus optional anchor identity.
{
	task_id!:  string
	skill:     "move_arm_to"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:            "move_arm_to"
	execution_pose!:  #Pose
	frame_id!:        string
	anchor?:          #ReferenceIdentity
} |
// grasp
{
	task_id!:  string
	skill:     "grasp"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:   "grasp"
	target!: #BaselineReference
} |
// release
{
	task_id!:  string
	skill:     "release"
	subtask!:  string & !=""
	previous_failure?: string
	tool!: "release"
} |
// scan
{
	task_id!:  string
	skill:     "scan"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:   "scan_label"
	level_m?: number
} |
// report
{
	task_id!:  string
	skill:     "report"
	subtask!:  string & !=""
	previous_failure?: string
	tool!:  "wms_report"
	bin_id!: string & !=""
	slot!:   string & !=""
} |
// resolve_reference is coordinator-local and not dispatched; keep the literal loose.
{
	task_id!:  string
	skill:     "resolve_reference"
	subtask!:  string & !=""
	previous_failure?: string
	target?: #BaselineReference
}

#Payload: #Operational | #Primitive
