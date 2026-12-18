// Semantic context for the robot-factory-floor (warehouse) application.
//
// One context defines EVERY agent-to-agent message of the application; the
// policy (policy.cue) maps a data name to this context plus one definition:
//   #Task    coordinator -> robot task        (#CarrierTask #ObserverTask #ArmTask)
//   #Result  robot -> sender result / peer answer (#CarrierResult #ObserverResult #ArmResult)
//   #PeerMessage  robot -> robot message
//   #Nack    semantic-context NACK, a control reply to a rejected request
//
// Sources: simulator fork branch semantic-context 39a1e245 (S), world
// pipeline/scenarios/stage2_world.yaml (W). Every enum, range and pattern
// cites its source. Stage-2 world only: when the world file changes, the drift
// test in the simulator (design step B5) fails until this file is edited.
//
// Fully defined: no bare string/_/{...}/[...]/number. Every string is an enum,
// a pattern or length-bounded; every number is bounded; every struct is a
// closed definition; every list has a bound.
import (
	"list"
	"math"
	"strings"
)

name: "/semantic-context/robot-factory-floor/v=1"

// ---------------------------------------------------------------------------
// Identifiers (finite, known sets)
// ---------------------------------------------------------------------------

// Robot ids = W robots[].id (stage2_world.yaml:68-114). They are the
// data-name component after "/sim/robots/" with "_" written %5F (S semantic.py:data_name).
#CarrierRobotId:  =~"^(?:team1_carrier|team2_carrier)$" // W:79,102 top_module tote_lift
#ObserverRobotId: =~"^(?:team1_observer|team2_observer)$" // W:68,91 top_module inventory_scanner
#ArmRobotId:      "arm" // W:114 kind manipulator
#RobotId:         =~"^(?:team1_carrier|team2_carrier|team1_observer|team2_observer|arm)$"

// A2A agent ids: robot id with "_"->"-", the arm is "manipulator" (S fleet.py:144-147).
#AgentId: =~"^(?:team1-carrier|team2-carrier|team1-observer|team2-observer|manipulator)$"

// WMS slot ids (S wms.py:21-22,83-91: unit-level-position per rack unit; W:136-232
// eight shelf units; W:741-750 floor slots and places).
#SlotId: =~"^(?:[12][WE][12]-(?:F|B1)-[1-6]|ST-[1-6]|DOCK|DOCK-2|WORKCELL)$"

// WMS places a bin may be delivered to (W:747-750; teams deliver to WORKCELL / DOCK, W:132-133).
#Place: =~"^(?:DOCK|DOCK-2|WORKCELL)$"

// Fixed-camera zones that are also places (W:728-735; S coordinator.py:1017-1020 camera_zone == destination).
#CameraZone: =~"^(?:DOCK|WORKCELL)$"

// Bin ids = every `label.id` in W objects[] (28 labelled bins, 4 digits, seed 2301, W:233-727).
#BinId: =~"^(?:1064|1309|1750|2183|2854|3049|3801|4139|4277|4381|4603|4754|5378|5812|5839|5877|5934|6356|7054|7132|7929|8323|8790|9276|9457|9730|9792|9834)$"

// Mission ids: "mission-" + team id (S missions.py:167); teams are team1, team2 (W:132-133).
#MissionId: =~"^mission-team[12]$"

// Room names reported in references (W:38-65; S baseline.py:38-44 room_of).
#RoomName: =~"^(?:Dock|Main Aisle|Charging|Aisle 1|Staging|Aisle 2|Workcell)$"

// Skills: the union of S scout.py:37-47 ScoutSkill and S manipulator.py:37 ManipulatorSkill.
// "resolve_reference" is coordinator-local and never dispatched (S coordinator.py comment), so it is absent.
#OperationalSkill: =~"^(?:inspect_stock|collect_bin|deliver_bin|receive_bin)$"
#PrimitiveSkill:   =~"^(?:observe|navigate|carry|drop|scan|report|move_arm_to|grasp|release)$"
#Skill:            =~"^(?:inspect_stock|collect_bin|deliver_bin|receive_bin|observe|navigate|carry|drop|scan|report|move_arm_to|grasp|release)$"

// Skills per role = the capabilities each Agent Card advertises (S cards.py:111-192,
// stage-2 labels=true; observers have can_transport=false so carry/drop/collect/deliver are
// removed, cards.py:190-192; arm skills cards.py:205-242).
#CarrierSkill:  =~"^(?:observe|navigate|carry|drop|scan|report|inspect_stock|collect_bin|deliver_bin)$"
#ObserverSkill: =~"^(?:observe|navigate|scan|report|inspect_stock)$"
#ArmSkill:      =~"^(?:observe|move_arm_to|grasp|release|receive_bin)$"

// Task ids: mission template ids (S missions.py:15-22,64-145,198-241). A per-skill pattern ties
// task_id to skill; a robot may only be given a task of a template that exists.
#GenericTaskId: =~"^[a-z][a-z0-9]*(?:-[a-z0-9]+){0,4}$" & strings.MaxRunes(40)

// ---------------------------------------------------------------------------
// Bounded numbers and text
// ---------------------------------------------------------------------------

// Whole numbers survive the protobuf Struct transport as floats (14.0), so integrality is
// tested numerically, not with `int`.
#Count: number & >=0 & <=1000 & math.MultipleOf(1)

// Building footprint 23.0 x 14.0 m, walls 4.0 m (W:31-36).
#X: number & >=0 & <=23
#Y: number & >=0 & <=14
#Z: number & >=0 & <=4
// A quaternion component.
#Qc: number & >=-1 & <=1
// Pose orientation must be a unit quaternion within 1e-6 (S schemas.py:21,24-31); the squared
// norm check below is equivalent to |norm-1| <= 1e-6 up to 2e-6.
#Unit: {q: [#Qc, #Qc, #Qc, #Qc], n: q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3] & >=0.999998 & <=1.000002}

// Level heights a scanner or pick can reach: bay floor 0.0, first board 0.768 (S wms.py:22),
// scout vertical reach <= 1.2 (W:90,111 vertical_reach_m: 1.2).
#LevelM: number & >=0 & <=1.2

// Free text written by an LLM, or relayed from one. Printable characters plus \n and \t
// (no other control characters), at least one non-space character, length bounded.
// Kept as text, not structured, because every field the receiver ACTS on is already a
// separate enum/number field; the text only explains.
#_TextChars: "(?:[^\\p{C}]|[\\n\\t])"
#Text400:   string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$" & strings.MaxRunes(400)
#Text1200:  string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$" & strings.MaxRunes(1200)
#Text4000:  string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$" & strings.MaxRunes(4000)
#Text20000: string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$" & strings.MaxRunes(20000)

// ---------------------------------------------------------------------------
// Shared structures
// ---------------------------------------------------------------------------

// A WMS order: bin, the slot the WMS records it in, the place it goes to (S mission_types.py:350-355).
#Order: {
	bin_id!: #BinId
	slot!:   #SlotId
	to!:     #Place
}

// Identity-only reference (S baseline.py:89-101).
#ReferenceIdentity: {
	description!: #Text400
	entity_id!:   =~"^[A-Za-z0-9_.:-]{1,64}$"
}

// Full reference to a perceived entity (S baseline.py:19-35). Pose is world frame, 7 values.
#BaselineReference: {
	description!: #Text400
	caption?:     #Text400 | null
	entity_id!:   =~"^[A-Za-z0-9_.:-]{1,64}$"
	pose!:        [#X, #Y, #Z, #Qc, #Qc, #Qc, #Qc]
	frame_id!:    "world"
	size?:        [number & >=0 & <=5, number & >=0 & <=5, number & >=0 & <=5] | null
	room?:        #RoomName | null
	_unit:        #Unit & {q: [pose[3], pose[4], pose[5], pose[6]]}
}

// What a robot reports a tool returned. The simulator's raw tool results (detection lists,
// poses) are NOT sent; code projects each onto this closed shape (design step B3).
#ObservedTool: =~"^(?:perceive|scan_label|pick_carry|drop|wms_report|grasp|move_arm_to|handoff_state)$"
#Observation: {
	tool!: #ObservedTool
	result!: {
		ok!:               bool
		detail?:           #Text1200
		label?:            #BinId // scan_label read (S labels.py:117-118)
		bearing_degrees?:  number & >=-180 & <=180
		detection_count?:  #Count // perceive
	}
}
#ToolResult: {
	observations!: [...#Observation] & list.MaxItems(40)
}

// A delivered report inside an operation (S coordinator.py:938-947).
#Report: {
	task_id!:     #GenericTaskId
	agent_id!:    #AgentId
	revision!:    #Count
	ok!:          bool | null
	detail!:      #Text1200 | null
	tool_result?: #ToolResult
}

#Teammate: {
	agent_id!:  #AgentId
	objective!: #OperationalSkill // S coordinator.py:999-1007, mission tasks after operational_mission
}

// The job an operational objective belongs to (S mission_types.py:364-378, built coordinator.py:991-1046).
#Operation: {
	mission_id!:       #MissionId
	command!:          #Text400
	revision!:         #Count
	order!:            #Order | null
	destination!:      #Place
	teammates!:        [...#Teammate] & list.MaxItems(5)
	reports!:          [...#Report] & list.MaxItems(8)
	camera_zone?:      #CameraZone
	candidate?:        #Order
	recorded_level_m?: #LevelM
	steps?:            [...#Text400] & list.MaxItems(6)
	on_failure?:       #Text400
	// destination is the order's place (S missions.py:193 (operational_mission); callers pass no other destination).
	if order != null {
		destination: order.to
	}
	// camera_zone is the destination when it has a fixed camera (S coordinator.py:1017-1020).
	if camera_zone != _|_ {
		destination: camera_zone
	}
}

// ---------------------------------------------------------------------------
// MESSAGE 1: coordinator -> robot task
// ---------------------------------------------------------------------------

// Every task carries task_id, skill and subtask (S coordinator.py:509-600, scout.py:60-89).
// subtask is the coordinator's instruction in words (LLM-authored, advisory: the actionable
// content is in skill/tool/pose/bin/slot). previous_failure is code-added on a retry and is
// the sender-visible error of the last attempt, bounded. (Common fields are written inline in
// #Task: embedding another definition next to `if` guards makes CUE reject the embedded fields.)

// Execution poses. Stage-2 scouts are planar: z = 0 and qx = qy = 0 (S coordinator.py:1314-1323,
// robot_server.py:52-60). A drop pose is where the bin is set down: floor or a first board.
// (0.0 and 1.0 arrive as floats, so the constants are bounds: CUE's `0` is an int and rejects 0.0.)
#Zero: number & >=0 & <=0
#One:  number & >=1 & <=1
#BasePose: [#X, #Y, #Zero, #Zero, #Zero, #Qc, #Qc]
#DropPose: [#X, #Y, #LevelM, #Zero, #Zero, #Qc, #Qc]
// Pick position: [x,y,z,0,0,0,1] (S coordinator.py:1143).
#PickPose: [#X, #Y, #LevelM, #Zero, #Zero, #Zero, #One]
// The arm's base is at (21.0, 5.0, 0.6) (W:114-118); a pose must be within the 0.85 m reach
// sphere (S reachability.py:14).
#ArmPose: [number & >=20.15 & <=21.85, number & >=4.15 & <=5.85, number & >=0 & <=1.45, #Qc, #Qc, #Qc, #Qc]

// One definition for all task variants; the role definitions below only narrow `skill`.
// Cross-field rules: skill fixes tool, which extra fields are allowed/required, and task_id.
#Task: {
	task_id!:          #GenericTaskId
	subtask!:          #Text1200
	previous_failure?: #Text4000
	skill!:            #Skill

	// Operational objectives carry an operation and no primitive fields (S scout.py:93-112,
	// manipulator.py:76-80). Steps are the fixed texts the coordinator writes (S coordinator.py:1034-1046).
	if skill == "inspect_stock" {
		task_id!:   =~"^inspect-stock(?:-[1-9])?$"
		operation!: #Operation
		operation: steps?: ["Locate the source", "Navigate with traffic clearance", "Observe and report stock"]
	}
	if skill == "collect_bin" {
		task_id!:   "collect-bin"
		operation!: #Operation
		operation: steps?: ["Locate the source", "Navigate with clearance", "Scan the source level", "Verify identity", "Request matching pick approval", "Load the tote"]
	}
	if skill == "deliver_bin" {
		task_id!:   "deliver-bin"
		operation!: #Operation
		operation: steps?: ["Locate the destination", "Navigate with clearance", "Get drop approval", "Set down the tote", "Report the verified move to the WMS"]
	}
	if skill == "receive_bin" {
		task_id!:   "receive-bin"
		operation!: #Operation
		operation: steps?: ["Look up the handoff", "Observe the delivered tote", "Verify reach and approval", "Grasp, lift and confirm receipt"]
	}

	// Primitive skills: tool is fixed by skill (S coordinator.py:73-83).
	if skill == "observe" {
		task_id!: =~"^(?:observe-survey(?:-[1-9])?|confirm-handoff)$"
		tool!:    "perceive"
	}
	if skill == "navigate" {
		task_id!:        =~"^(?:navigate-(?:pickup|place)|navigate-survey(?:-[1-9])?)$"
		tool!:           "move_base_to"
		execution_pose!: #BasePose
		frame_id!:       "world"
		anchor?:         #ReferenceIdentity
		_unit:           #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
	}
	if skill == "carry" {
		task_id!: "carry-bin"
		tool!:    "pick_carry"
		// Exactly one of a coordinator-selected reference or a pick position
		// (S scout.py:133-166, coordinator.py:1128-1146); _one counts the present ones.
		target?:    #BaselineReference
		pick_pose?: #PickPose
		frame_id?:  "world"
		_one:       len([if target != _|_ {1}, if pick_pose != _|_ {1}]) & 1
	}
	if skill == "drop" {
		task_id!:        "drop-bin"
		tool!:           "drop"
		execution_pose!: #DropPose
		frame_id!:       "world"
		cargo?:          #ReferenceIdentity
		_unit:           #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
	}
	if skill == "scan" {
		task_id!:  "scan-bin"
		tool!:     "scan_label"
		level_m?:  #LevelM
	}
	if skill == "report" {
		task_id!: "report-move"
		tool!:    "wms_report"
		bin_id!:  #BinId
		slot!:    #SlotId
	}
	if skill == "move_arm_to" {
		task_id!:        #GenericTaskId
		tool!:           "move_arm_to"
		execution_pose!: #ArmPose
		frame_id!:       "world"
		anchor?:         #ReferenceIdentity
		_unit:           #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
	}
	if skill == "grasp" {
		task_id!: #GenericTaskId
		tool!:    "grasp"
		target!:  #BaselineReference
	}
	if skill == "release" {
		task_id!: #GenericTaskId
		tool!:    "release"
	}
}

#CarrierTask:  #Task & {skill!: #CarrierSkill}
#ObserverTask: #Task & {skill!: #ObserverSkill}
#ArmTask:      #Task & {skill!: #ArmSkill}

// ---------------------------------------------------------------------------
// MESSAGE 2: robot -> robot peer message
// ---------------------------------------------------------------------------

// The job a peer message shares: the operation's public part (S episode.py:1023-1040)
// or, for a traffic request, only the route intent (S episode.py:1023-1040).
#TrafficPoint: [#X, #Y]
#TrafficConflict: {
	request_id!:    =~"^route-[1-9][0-9]{0,3}$"
	robot_id!:      #RobotId
	crossings!:     [...#TrafficPoint] & list.MaxItems(20)
	shared_zones!:  [...#Count] & list.MaxItems(20)
	decision!:      bool | null
	cleared!:       bool
}
#TrafficRequest: {
	ok!:         bool
	request_id!: =~"^route-[1-9][0-9]{0,3}$"
	robot_id!:   #RobotId
	pose!:       [#X, #Y, #Z, #Qc, #Qc, #Qc, #Qc]
	route!:      [...#TrafficPoint] & list.MinItems(2) & list.MaxItems(40)
	state!:      "pending" | "moving" | "closed"
	conflicts!:  [...#TrafficConflict] & list.MaxItems(5)
}
#JobContext: {
	mission_id?:      #MissionId
	revision?:        #Count
	command?:         #Text400
	order?:           #Order | null
	destination?:     #Place
	traffic_request?: #TrafficRequest
}

// text is LLM-to-LLM: the receiver answers in words with its own tools, so it stays text.
#PeerMessage: {
	peer_message!: {
		from!:        #RobotId
		text!:        #Text1200
		exchange_id!: =~"^[A-Za-z0-9._-]{1,120}-peer-[1-9][0-9]{0,3}$"
		mission_id!:  #MissionId | null
		job_context?: #JobContext
	}
}

// ---------------------------------------------------------------------------
// MESSAGE 3: robot result / peer answer
// ---------------------------------------------------------------------------

// Reasons the robot policy refuses a call (S agent_policy.py refuse() kinds).
#FaultKind: =~"^(?:duplicate_effect|malformed_decision|missing_prerequisite|off_task_tool|peer_not_linked|superseded_task|unexecuted_tool|destination_occupied|tool_selection|unverified_identity)$"

// The sender's skill echoed; "answer" for a peer reply, "unknown" when the payload could
// not be parsed (S scout.py:250,297, agent_policy.py:722-742).
#Result: {
	ok!:                     bool
	robot_id!:               #RobotId
	skill!:                  =~"^(?:inspect_stock|collect_bin|deliver_bin|receive_bin|observe|navigate|carry|drop|scan|report|move_arm_to|grasp|release|answer|unknown)$"
	detail!:                 #Text4000
	tool_result?:            #ToolResult
	llm_steps?:              #Count
	protocol_faults?:        #Count
	fault_kinds?:            [...#FaultKind] & list.MaxItems(50)
	provenance?:             #Text400
	model_latency_seconds?:  number & >=0 & <=3600
	token_usage?: {
		input_tokens?:  number & >=0 & <=1000000000
		output_tokens?: number & >=0 & <=1000000000
		total_tokens?:  number & >=0 & <=1000000000
	}
	transcript?: [...#Text20000] & list.MaxItems(300)
}
#CarrierResult:  #Result & {robot_id!: #CarrierRobotId, skill!: =~"^(?:observe|navigate|carry|drop|scan|report|inspect_stock|collect_bin|deliver_bin|answer|unknown)$"}
#ObserverResult: #Result & {robot_id!: #ObserverRobotId, skill!: =~"^(?:observe|navigate|scan|report|inspect_stock|answer|unknown)$"}
#ArmResult:      #Result & {robot_id!: #ArmRobotId, skill!: =~"^(?:observe|move_arm_to|grasp|release|receive_bin|answer|unknown)$"}

// ---------------------------------------------------------------------------
// MESSAGE 4: semantic-context NACK (S semantic.py:_NACK, Violation.nack)
// ---------------------------------------------------------------------------

#Nack: {
	ok!:     false
	detail!: #Text20000
	nack!: {
		type!:      "semantic-context-nack"
		data_name!: =~"^/sim/robots/[A-Za-z0-9%]{1,40}/(?:task|peer|result)$"
		context!:   "/semantic-context/robot-factory-floor/v=1"
		message?:   =~"^#[A-Za-z]{1,30}$"
		error!:     #Text20000
	}
}
