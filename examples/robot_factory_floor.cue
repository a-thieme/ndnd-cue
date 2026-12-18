// Stage-2 warehouse messages. policy.cue selects one definition below by Data name.
// In CUE, ! means required, ? optional, | either choice, and & both constraints. A #definition closes a record to unlisted fields.
// Sources: simulator semantic-context 39a1e245 and pipeline/scenarios/stage2_world.yaml (W).
import (
	"list"
	"math"
	"strings"
)

name: "/semantic-context/robot-factory-floor/v=1"

// What a coordinator can ask a carrier to do: exactly one of these.
// Content of /sim/robots/<carrierID>/task
#CarrierTask: #GoTo | #PickUpBin | #DropOffBin

// Drive to a spot on the factory floor (metres), e.g. {task: "go_to", x: 12.2, y: 9.8}.
#GoTo: {
	task!:             "go_to"
	x!:                #X
	y!:                #Y
	previous_failure?: #PreviousFailure
}

// Pick up a bin from its shelf slot, e.g. {task: "pick_up_bin", bin: "9276", slot: "1E2-F-2"}.
#PickUpBin: {
	task!:             "pick_up_bin"
	bin!:              #BinId  // the label the carrier should find there
	slot!:             #SlotId // where the bin stands
	previous_failure?: #PreviousFailure
}

// Put a bin down at a place, e.g. {task: "drop_off_bin", bin: "9276", at: "WORKCELL"}.
#DropOffBin: {
	task!:             "drop_off_bin"
	bin!:              #BinId
	at!:               #Place
	previous_failure?: #PreviousFailure
}

// What the carrier answers, e.g. {result: "wrong_bin"}.
// Content of /sim/robots/<carrierID>/result
#CarrierReply: {
	result!: "done" | "bin_not_found" | "wrong_bin" | "path_blocked" | "gripper_fault"
}

// Why the last attempt failed (a retry task carries this), or "rejected" if the message was refused.
#PreviousFailure: "bin_not_found" | "wrong_bin" | "path_blocked" | "gripper_fault" | "rejected"

// What a coordinator can ask an observer to do.
#ObserverTask: #CheckSlot | #FindBin

// Look at one slot and read the label there, e.g. {task: "check_slot", slot: "1E2-F-2"}.
#CheckSlot: {
	task!: "check_slot"
	slot!: #SlotId
}

// Search for a bin, e.g. {task: "find_bin", bin: "9276"}.
#FindBin: {
	task!: "find_bin"
	bin!:  #BinId
}

// What the observer answers, e.g. {result: "found", bin: "9276", slot: "1E2-F-3"}.
#ObserverReply: {result!: "found", bin!: #BinId, slot!: #SlotId} |
	{result!: "empty_slot" | "not_found"}

// A refused message gets a negative acknowledgement listing what was wrong, e.g.
// {violations: [{path: "slot", reason: "invalid_value"}]}. No error text travels.
#Nack: {
	violations!: [#Violation, ...#Violation] & list.MaxItems(5)
}

// One broken rule, e.g. {path: "x", reason: "out_of_bounds"}.
// "$" is the message itself; a leading definition name is dropped.
#Violation: {
	path!:   #FieldPath
	reason!: #Reason
}

// Why a field was refused.
#Reason: "missing" | "not_allowed" | "out_of_bounds" | "wrong_type" | "invalid_value" | "conflict"

// A dotted field path, e.g. "operation.order.slot" or "teammates.0.agent_id".
#FieldPath: =~"^(?:\\$|[A-Za-z_][A-Za-z0-9_]*(?:\\.(?:[A-Za-z_][A-Za-z0-9_]*|[0-9]{1,3}))*)$" & strings.MaxRunes(120)

// The fixed arm handles a handoff, e.g. skill: "grasp".
#ArmTask: {
	skill!: #ArmSkill | error("invalid value \"\(skill)\": expected an arm skill")
	#Task[skill]
}

// The arm confirms receipt, e.g. robot_id: "arm", skill: "receive_bin".
#ArmResult: #Result & {robot_id!: #ArmRobotId, skill!: #ArmSkill | #Reply}

// One robot asks another a question, e.g. "Is that bin 9276?" (episode.py:1023-1040).
#PeerMessage: {
	peer_message!: {
		from!:        #RobotId
		text!:        #Text1200
		exchange_id!: #ExchangeId
		mission_id!:  #MissionId | null
		job_context?: #JobContext
	}
}

// Skills are the actions advertised on each robot's card (cards.py:111-242).
// An error(...) alternative replaces a long list of conflicts with one hint.

// Manipulator actions, e.g. "release" a tote.
#ArmSkill: "observe" | "move_arm_to" | "grasp" | "release" | "receive_bin"

// Arm tasks keep the legacy forms: a skill, a mission task_id and a human
// instruction (subtask), with an optional retry explanation. Next round.
// Look up just that skill, e.g. "move_arm_to" selects #MoveArmTo.
_legacy: {
	subtask!:          #Text1200
	previous_failure?: #Text4000
}

#Task: {
	observe:     {_observe, _legacy}
	move_arm_to: #MoveArmTo
	grasp:       #Grasp
	release:     #Release
	receive_bin: #ReceiveBin
}

// Look around, e.g. confirm that the tote reached the arm.
_observe: {
	skill!:            "observe"
	task_id!:          #ObserveId
	tool!:             "perceive"
}

// Move the gripper, e.g. to [21, 4.45, 0.58, 1, 0, 0, 0].
#MoveArmTo: {
	skill!:            "move_arm_to"
	task_id!:          #GenericTaskId
	subtask!:          #Text1200
	previous_failure?: #Text4000
	tool!:             "move_arm_to"
	execution_pose!:   #ArmPose
	frame_id!:         "world"
	anchor?:           #ReferenceIdentity
	_unit:             #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
}

// Close the gripper on a visible target, e.g. entity "bin_green_1".
#Grasp: {
	skill!:            "grasp"
	task_id!:          #GenericTaskId
	subtask!:          #Text1200
	previous_failure?: #Text4000
	tool!:             "grasp"
	target!:           #BaselineReference
}

// Open the gripper, e.g. task_id: "release-tote".
#Release: {
	skill!:            "release"
	task_id!:          #GenericTaskId
	subtask!:          #Text1200
	previous_failure?: #Text4000
	tool!:             "release"
}

// Multi-step tasks carry an operation instead of a tool. If steps are supplied,
// they must match the coordinator's instructions exactly (coordinator.py:1034-1046).

// Accept a handoff, e.g. lift the delivered tote at WORKCELL (arm, legacy).
#ReceiveBin: {
	skill!:            "receive_bin"
	task_id!:          "receive-bin"
	subtask!:          #Text1200
	previous_failure?: #Text4000
	operation!:        #Operation & {steps?: [
		"Look up the handoff", "Observe the delivered tote", "Verify reach and approval",
		"Grasp, lift and confirm receipt",
	]}
}

// The legacy team job for the arm.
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
	if order != null {
		destination: order.to
	}
	if camera_zone != _|_ {
		destination: camera_zone
	}
}

// A WMS order, e.g. move 9276 from 1E2-F-2 to WORKCELL (mission_types.py:350-355).
#Order: {
	bin_id!: #BinId
	slot!:   #SlotId
	to!:     #Place
}

// A partner's assignment, e.g. team1-observer inspects stock.
#Teammate: {
	agent_id!:  #AgentId
	objective!: #OperationalSkill
}

// Only multi-step objectives appear on the team roster (coordinator.py:999-1007).
#OperationalSkill: "inspect_stock" | "collect_bin" | "deliver_bin" | "receive_bin"

// The legacy report for the arm.
#Report: {
	task_id!:     #GenericTaskId
	agent_id!:    #AgentId
	revision!:    #Count
	ok!:          bool | null
	detail!:      #Text1200 | null
	tool_result?: #ToolResult
}

// Common result fields, e.g. ok: true, detail: "Scanned 9276" (agent_policy.py:722-742).
#Result: {
	_telemetry
	ok!:       bool
	robot_id!: #RobotId
	skill!:    #ArmSkill | #Reply
	detail!:   #Text4000
}

// Run statistics and logs: genuinely variable, so bounded text stays.
_telemetry: {
	tool_result?:           #ToolResult
	llm_steps?:             #Count
	protocol_faults?:       #Count
	fault_kinds?:           [...#FaultKind] & list.MaxItems(50)
	provenance?:            #Text400
	model_latency_seconds?: number & >=0 & <=3600
	token_usage?: {
		input_tokens?:  #Tokens
		output_tokens?: #Tokens
		total_tokens?:  #Tokens
	}
	transcript?: [...#Text20000] & list.MaxItems(300)
}

// Non-task replies: "answer" to a peer or "unknown" on a parse failure (scout.py:250,297).
#Reply: "answer" | "unknown"

// Model usage, e.g. 512 input tokens.
#Tokens: number & >=0 & <=1000000000

// Reasons for refusing a call, e.g. "off_task_tool" (agent_policy.py refuse).
#FaultKind: "duplicate_effect" | "malformed_decision" | "missing_prerequisite" |
	"off_task_tool" | "peer_not_linked" | "superseded_task" | "unexecuted_tool" |
	"destination_occupied" | "tool_selection" | "unverified_identity"

// Only projected observations travel on the wire, e.g. one successful scan.
#ToolResult: {
	observations!: [...#Observation] & list.MaxItems(40)
}

// A tool's public reading, e.g. {tool: "scan_label", result: {ok: true, label: "9276"}}.
#Observation: {
	tool!: #ObservedTool
	result!: {
		ok!:              bool
		detail?:          #Text1200
		label?:           #BinId
		bearing_degrees?: number & >=-180 & <=180
		detection_count?: #Count
	}
}

// Tools whose output can be shared, e.g. "perceive" (agent_policy.py).
#ObservedTool: "perceive" | "scan_label" | "pick_carry" | "drop" |
	"wms_report" | "grasp" | "move_arm_to" | "handoff_state"

// The public part of a peer's job, e.g. a request to cross an aisle (episode.py:1023-1040).
#JobContext: {
	mission_id?:      #MissionId
	revision?:        #Count
	command?:         #Text400
	order?:           #Order | null
	destination?:     #Place
	traffic_request?: #TrafficRequest
}

// A planned trip, e.g. route-1 awaiting clearance.
#TrafficRequest: {
	ok!:         bool
	request_id!: #RouteId
	robot_id!:   #RobotId
	pose!:       #WorldPose
	route!:      [...#TrafficPoint] & list.MaxItems(40) & list.MinItems(2)
	state!:      "pending" | "moving" | "closed"
	conflicts!:  [...#TrafficConflict] & list.MaxItems(5)
}

// Two routes overlap, e.g. at crossing [12, 9].
#TrafficConflict: {
	request_id!:   #RouteId
	robot_id!:     #RobotId
	crossings!:    [...#TrafficPoint] & list.MaxItems(20)
	shared_zones!: [...#Count] & list.MaxItems(20)
	decision!:     bool | null
	cleared!:      bool
}

// A lightweight pointer to cargo or a landmark, e.g. "bin_green_1" (baseline.py:89-101).
#ReferenceIdentity: {
	description!: #Text400
	entity_id!:   #EntityId
}

// A perceived object with a world pose, e.g. a green bin in Aisle 1 (baseline.py:19-35).
#BaselineReference: {
	description!: #Text400
	caption?:     #Text400 | null
	entity_id!:   #EntityId
	pose!:        #WorldPose
	frame_id!:    "world"
	size?:        [#Dimension, #Dimension, #Dimension] | null
	room?:        #RoomName | null
	_unit:        #Unit & {q: [pose[3], pose[4], pose[5], pose[6]]}
}

// Positions in metres. Poses append orientation [qx, qy, qz, qw] to [x, y, z].

// A route waypoint, e.g. [12, 9].
#TrafficPoint: [#X, #Y]
// A position and orientation anywhere indoors, e.g. [7, 5, 0.4, 0, 0, 0, 1].
#WorldPose: [#X, #Y, #Z, #Qc, #Qc, #Qc, #Qc]
// Arm reach box: 0.85 m around [21, 5, 0.6], clipped at the floor (W:114-118, reachability.py:14).
#ArmPose: [number & >=20.15 & <=21.85, number & >=4.15 & <=5.85, number & >=0 & <=1.45, #Qc, #Qc, #Qc, #Qc]

// Building length, width and height, e.g. the far corner is [23, 14, 4] (W:31-36).
#X: number & >=0 & <=23
#Y: number & >=0 & <=14
#Z: number & >=0 & <=4
// One side of a detected object, e.g. 0.42 m.
#Dimension: number & >=0 & <=5
// Vertical scanner and lift reach, e.g. 0.768 m (W:90,111; wms.py:22).
#LevelM: number & >=0 & <=1.2
// One quaternion component, e.g. -0.5.
#Qc: number & >=-1 & <=1
// Check squared length near 1, e.g. [0, 0, 0, 1] passes (schemas.py:21-31).
#Unit: {
	q: [#Qc, #Qc, #Qc, #Qc]
	n: q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3] & >=0.999998 & <=1.000002
}

// Protobuf can send whole counts as floats, e.g. 1.0 and 14.0.
#Count: number & >=0 & <=1000 & math.MultipleOf(1)

// Warehouse directory (W:68-114). A robot ID such as team1_carrier becomes
// team1%5Fcarrier in a Data name, but team1-carrier on the agent roster.
#RobotId:         #CarrierRobotId | #ObserverRobotId | #ArmRobotId
#CarrierRobotId:  "team1_carrier" | "team2_carrier" | error("expected team1_carrier or team2_carrier")
#ObserverRobotId: "team1_observer" | "team2_observer" | error("expected team1_observer or team2_observer")
#ArmRobotId:      "arm"
// Agent roster, e.g. the arm answers to "manipulator" (fleet.py:144-147).
#AgentId: "team1-carrier" | "team2-carrier" | "team1-observer" | "team2-observer" | "manipulator"
// Team jobs, e.g. "mission-team1" (missions.py:167, W:132-133).
#MissionId: "mission-team1" | "mission-team2"
// Named rooms, e.g. "Main Aisle" (W:38-65).
#RoomName: "Dock" | "Main Aisle" | "Charging" | "Aisle 1" | "Staging" | "Aisle 2" | "Workcell"
// Where a bin can be delivered, e.g. "DOCK-2" (W:747-750).
#Place: "DOCK" | "DOCK-2" | "WORKCELL"
// Destinations with fixed cameras, e.g. "WORKCELL" (W:728-735).
#CameraZone: "DOCK" | "WORKCELL"

// All 28 printed bin labels, e.g. "9276" (W:233-727, seed 2301).
#BinIds: [
	"1064", "1309", "1750", "2183", "2854", "3049", "3801",
	"4139", "4277", "4381", "4603", "4754", "5378", "5812",
	"5839", "5877", "5934", "6356", "7054", "7132", "7929",
	"8323", "8790", "9276", "9457", "9730", "9792", "9834",
	]
#BinId: or(#BinIds) | error("expected a printed bin label, e.g. 9276")

// The 105 WMS slots: one row per rack level, then staging and places.
// Example: 1E2-F-2 is position 2 on the floor of rack 1E2 (W:136-232,741-750; wms.py:83-91).
#SlotIds: [
	"1W1-F-1", "1W1-F-2", "1W1-F-3", "1W1-F-4", "1W1-F-5", "1W1-F-6",
	"1W1-B1-1", "1W1-B1-2", "1W1-B1-3", "1W1-B1-4", "1W1-B1-5", "1W1-B1-6",
	"1W2-F-1", "1W2-F-2", "1W2-F-3", "1W2-F-4", "1W2-F-5", "1W2-F-6",
	"1W2-B1-1", "1W2-B1-2", "1W2-B1-3", "1W2-B1-4", "1W2-B1-5", "1W2-B1-6",
	"1E1-F-1", "1E1-F-2", "1E1-F-3", "1E1-F-4", "1E1-F-5", "1E1-F-6",
	"1E1-B1-1", "1E1-B1-2", "1E1-B1-3", "1E1-B1-4", "1E1-B1-5", "1E1-B1-6",
	"1E2-F-1", "1E2-F-2", "1E2-F-3", "1E2-F-4", "1E2-F-5", "1E2-F-6",
	"1E2-B1-1", "1E2-B1-2", "1E2-B1-3", "1E2-B1-4", "1E2-B1-5", "1E2-B1-6",
	"2W1-F-1", "2W1-F-2", "2W1-F-3", "2W1-F-4", "2W1-F-5", "2W1-F-6",
	"2W1-B1-1", "2W1-B1-2", "2W1-B1-3", "2W1-B1-4", "2W1-B1-5", "2W1-B1-6",
	"2W2-F-1", "2W2-F-2", "2W2-F-3", "2W2-F-4", "2W2-F-5", "2W2-F-6",
	"2W2-B1-1", "2W2-B1-2", "2W2-B1-3", "2W2-B1-4", "2W2-B1-5", "2W2-B1-6",
	"2E1-F-1", "2E1-F-2", "2E1-F-3", "2E1-F-4", "2E1-F-5", "2E1-F-6",
	"2E1-B1-1", "2E1-B1-2", "2E1-B1-3", "2E1-B1-4", "2E1-B1-5", "2E1-B1-6",
	"2E2-F-1", "2E2-F-2", "2E2-F-3", "2E2-F-4", "2E2-F-5", "2E2-F-6",
	"2E2-B1-1", "2E2-B1-2", "2E2-B1-3", "2E2-B1-4", "2E2-B1-5", "2E2-B1-6",
	"ST-1", "ST-2", "ST-3", "ST-4", "ST-5", "ST-6", "DOCK", "DOCK-2", "WORKCELL",
	]
#SlotId: or(#SlotIds) | error("expected a warehouse slot, e.g. 1E2-F-2, ST-1 or DOCK")

// Generated identifiers and text.

// Mission template names, e.g. "move-arm" (missions.py:15-22,64-145,198-241).
#GenericTaskId: =~"^[a-z][a-z0-9]*(?:-[a-z0-9]+){0,4}$" & strings.MaxRunes(40)
// Surveys can be unnumbered or have one round suffix, e.g. "-2".
#Rounds: ["", "-1", "-2", "-3", "-4", "-5", "-6", "-7", "-8", "-9"]
// Observation, e.g. "observe-survey-1" or "confirm-handoff".
#ObserveId: "confirm-handoff" | or([for suffix in #Rounds {"observe-survey\(suffix)"}]) |
	error("expected confirm-handoff or an observe-survey task")
// Perception identifier, e.g. "bin_green_1".
#EntityId: =~"^[A-Za-z0-9_.:-]{1,64}$"
// Traffic request number, e.g. "route-12".
#RouteId: =~"^route-[1-9][0-9]{0,3}$"
// Peer conversation, e.g. "ep1-team1-carrier-peer-1".
#ExchangeId: =~"^[A-Za-z0-9._-]{1,120}-peer-[1-9][0-9]{0,3}$"

// Human text, e.g. "Scan again." Allow tabs and newlines but no other controls.
// Require a non-space character. Each use below also limits Unicode length.
#_TextChars: "(?:[^\\p{C}]|[\\n\\t])"
#Text: string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$"
#Text400:   #Text & strings.MaxRunes(400)   // command
#Text1200:  #Text & strings.MaxRunes(1200)  // instruction or peer question
#Text4000:  #Text & strings.MaxRunes(4000)  // outcome or retry explanation
#Text20000: #Text & strings.MaxRunes(20000) // transcript entry
