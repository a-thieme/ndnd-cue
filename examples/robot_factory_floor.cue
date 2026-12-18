// Stage-2 warehouse messages. policy.cue selects one of the eight definitions
// below by Data name. In CUE, ! means required, ? optional, | either choice,
// and & both constraints. A #definition closes a record to unlisted fields.
// Sources: simulator semantic-context 39a1e245 and pipeline/scenarios/stage2_world.yaml (W).
import (
	"list"
	"math"
	"strings"
)

name: "/semantic-context/robot-factory-floor/v=1"

// A task tells a robot what to do. Its skill selects one task form by name.
// A result tells the sender what happened; a peer reply uses skill "answer".

// Carriers can move totes, e.g. skill: "carry". Carrier tasks carry no free text:
// the receiving agent words its own instruction from these fields.
#CarrierTask: {
	skill!: #CarrierSkill | error("invalid value \"\(skill)\": expected a carrier skill")
	#CarrierForm[skill]
}

// A carrier reports a move, e.g. robot_id: "team1_carrier", skill: "drop", outcome: "done".
// A reply to a peer (skill "answer") keeps the legacy result until the peer round.
#CarrierResult: {
	skill!: #CarrierSkill | #Reply | error("invalid value \"\(skill)\": expected a carrier skill, answer or unknown")
	#CarrierReply[skill]
}

// Observers can inspect stock, e.g. skill: "scan", but cannot carry it.
#ObserverTask: {
	skill!: #ObserverSkill | error("invalid value \"\(skill)\": expected an observer skill")
	#Task[skill]
}

// An observer reports a reading, e.g. robot_id: "team2_observer", skill: "scan".
#ObserverResult: #Result & {robot_id!: #ObserverRobotId, skill!: #ObserverSkill | #Reply}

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

// A rejected message gets a negative acknowledgement naming where and why, e.g.
// {path: "slot", reason: "invalid_value"}. The sender re-validates what it sent to
// read the CUE error locally; no error text travels (semantic.py).
#Nack: {
	ok!: false
	nack!: {
		type!:       "semantic-context-nack"
		data_name!:  #RejectedName
		context!:    "/semantic-context/robot-factory-floor/v=1"
		message?:    #MessageName
		violations!: [#Violation, ...#Violation] & list.MaxItems(5)
	}
}

// One broken rule, e.g. {path: "execution_pose.0", reason: "out_of_bounds"}.
// "$" is the message itself; a leading definition name is dropped.
#Violation: {
	path!:   #FieldPath
	reason!: #Reason
}

// Why a field was refused.
#Reason: "missing" | "not_allowed" | "out_of_bounds" | "wrong_type" | "invalid_value" | "conflict"

// A dotted field path, e.g. "operation.order.slot" or "teammates.0.agent_id".
#FieldPath: =~"^(?:\\$|[A-Za-z_][A-Za-z0-9_]*(?:\\.(?:[A-Za-z_][A-Za-z0-9_]*|[0-9]{1,3}))*)$" & strings.MaxRunes(120)

// Skills are the actions advertised on each robot's card (cards.py:111-242).
// An error(...) alternative replaces a long list of conflicts with one hint.

// Carriers can do an observer's work and transport totes, e.g. "deliver_bin".
#CarrierSkill: #ObserverSkill | "carry" | "drop" | "collect_bin" | "deliver_bin"

// Mobile inspection actions, e.g. "navigate" to a shelf.
#ObserverSkill: "observe" | "navigate" | "scan" | "report" | "inspect_stock"

// Manipulator actions, e.g. "release" a tote.
#ArmSkill: "observe" | "move_arm_to" | "grasp" | "release" | "receive_bin"

// A carrier task is a skill, a mission task_id and the structured values for that skill.
// A retry names the previous failure (coordinator.py:509-600). "navigate" selects _navigate.
// To add a skill, write a form, register it here and add it to the role lists.
#CarrierForm: {
	observe:       {_observe, _retry}
	navigate:      {_navigate, _retry}
	scan:          {_scan, _retry}
	report:        {_report, _retry}
	carry:         #Carry
	drop:          #Drop
	inspect_stock: #CarrierInspect
	collect_bin:   #CollectBin
	deliver_bin:   #DeliverBin
}

// Why the last attempt failed, e.g. {outcome: "no_label", slot: "1E2-F-2"}, or a rejected
// field, e.g. {outcome: "rejected", violation: {message: "#CarrierTask", path: "slot", reason: "missing"}}.
#PreviousFailure: {
	outcome!: #ProblemOutcome | "rejected"
	bin_id?:  #BinId
	slot?:    #SlotId
	violation?: {
		message!: #MessageName
		path!:    #FieldPath
		reason!:  #Reason
	}
	// The violation is present exactly when the failure was a rejection.
	if outcome == "rejected" {
		violation!: _
	}
	if outcome != "rejected" {
		violation?: error("a violation is allowed only when the outcome is rejected")
	}
}

// Open helpers shared by several forms (a closed definition cannot be embedded twice).
_retry: {previous_failure?: #PreviousFailure}

// Observer and arm tasks keep the legacy forms: a skill, a mission task_id and a human
// instruction (subtask), with an optional retry explanation. Next round.
// Look up just that skill, e.g. "move_arm_to" selects #MoveArmTo.
_legacy: {
	subtask!:          #Text1200
	previous_failure?: #Text4000
}

#Task: {
	observe:     {_observe, _legacy}
	navigate:    {_navigate, _legacy}
	scan:        {_scan, _legacy}
	report:      {_report, _legacy}
	move_arm_to: #MoveArmTo
	grasp:       #Grasp
	release:     #Release

	inspect_stock: #InspectStock
	receive_bin:   #ReceiveBin
}

// Single-tool tasks (coordinator.py:73-83; missions.py:15-22,64-145,198-241).

// Look around, e.g. confirm that the tote reached the arm.
_observe: {
	skill!:            "observe"
	task_id!:          #ObserveId
	tool!:             "perceive"
}

// Drive to a world pose, e.g. [12, 9, 0, 0, 0, 0, 1] for pickup.
_navigate: {
	skill!:            "navigate"
	task_id!:          #NavigateId
	tool!:             "move_base_to"
	execution_pose!:   #BasePose
	frame_id!:         "world"
	anchor?:           #ReferenceIdentity
	_unit:             #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
}

// Read a bin label, e.g. at level_m: 0.768 on the first board.
_scan: {
	skill!:            "scan"
	task_id!:          "scan-bin"
	tool!:             "scan_label"
	level_m?:          #LevelM
}

// Pick up a perceived bin or pick at a position, e.g. [1, 2, 0, 0, 0, 0, 1].
#Carry: {
	skill!:            "carry"
	task_id!:          "carry-bin"
	previous_failure?: #PreviousFailure
	tool!:             "pick_carry"
	target?:           #BaselineReference
	pick_pose?:        #PickPose
	frame_id?:         "world"
	// Count only once the task arrives, not while loading this definition (scout.py:133-166).
	if skill == "carry" {
		_one: len([if target != _|_ {1}, if pick_pose != _|_ {1}]) & 1
	}
}

// Set down the tote, e.g. at [21, 4.3, 0, 0, 0, 0, 1].
#Drop: {
	skill!:            "drop"
	task_id!:          "drop-bin"
	previous_failure?: #PreviousFailure
	tool!:             "drop"
	execution_pose!:   #DropPose
	frame_id!:         "world"
	cargo?:            #ReferenceIdentity
	_unit:             #Unit & {q: [execution_pose[3], execution_pose[4], execution_pose[5], execution_pose[6]]}
}

// Update the warehouse management system (WMS), e.g. bin "9276" is at "DOCK".
_report: {
	skill!:            "report"
	task_id!:          "report-move"
	tool!:             "wms_report"
	bin_id!:           #BinId
	slot!:             #SlotId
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

// Survey inventory, e.g. check whether slot 1E2-F-2 is occupied (observer, legacy).
#InspectStock: {
	skill!:            "inspect_stock"
	task_id!:          #InspectId
	subtask!:          #Text1200
	previous_failure?: #Text4000
	operation!:        #Operation & {steps?: [
		"Locate the source", "Navigate with traffic clearance", "Observe and report stock",
	]}
}

// The same survey for a carrier.
#CarrierInspect: {
	skill!:     "inspect_stock"
	task_id!:   #InspectId
	previous_failure?: #PreviousFailure
	operation!: #CarrierOperation & {steps?: [
		"Locate the source", "Navigate with traffic clearance", "Observe and report stock",
	]}
}

// Fetch a tote, e.g. collect bin 9276 from its recorded slot.
#CollectBin: {
	skill!:     "collect_bin"
	task_id!:   "collect-bin"
	previous_failure?: #PreviousFailure
	operation!: #CarrierOperation & {steps?: [
		"Locate the source", "Navigate with clearance", "Scan the source level",
		"Verify identity", "Request matching pick approval", "Load the tote",
	]}
}

// Transport a loaded tote, e.g. deliver bin 9276 to WORKCELL.
#DeliverBin: {
	skill!:     "deliver_bin"
	task_id!:   "deliver-bin"
	previous_failure?: #PreviousFailure
	operation!: #CarrierOperation & {steps?: [
		"Locate the destination", "Navigate with clearance", "Get drop approval",
		"Set down the tote", "Report the verified move to the WMS",
	]}
}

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

// The shared team job, e.g. mission-team1 revision 0 (mission_types.py:364-378).
// For a carrier the order says what to do; a command is kept only for an operator's
// own request with no order, which is genuinely variable text.
#CarrierOperation: {
	mission_id!:       #MissionId
	revision!:         #Count
	order!:            #Order | null
	destination!:      #Place
	teammates!:        [...#Teammate] & list.MaxItems(5)
	reports!:          [...#CarrierReport] & list.MaxItems(8)
	camera_zone?:      #CameraZone
	candidate?:        #Order
	recorded_level_m?: #LevelM
	steps?:            [...#CarrierStep] & list.MaxItems(6)
	if order == null {
		command?: #Text400
	}
	// Order and camera must agree with the destination (coordinator.py:991-1046).
	if order != null {
		destination: order.to
	}
	if camera_zone != _|_ {
		destination: camera_zone
	}
}

// The fixed instructions the coordinator can list, one set per skill above.
#CarrierStep: "Locate the source" | "Navigate with traffic clearance" | "Observe and report stock" |
	"Navigate with clearance" | "Scan the source level" | "Verify identity" |
	"Request matching pick approval" | "Load the tote" | "Locate the destination" |
	"Get drop approval" | "Set down the tote" | "Report the verified move to the WMS"

// The legacy team job for observers and the arm.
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

// An earlier outcome shared with the team, e.g. no label read (coordinator.py:938-947).
#CarrierReport: {
	task_id!:     #GenericTaskId
	agent_id!:    #AgentId
	revision!:    #Count
	ok!:          bool | null
	outcome!:     #Outcome | null
	tool_result?: #ToolResult
}

// The legacy report for observers and the arm.
#Report: {
	task_id!:     #GenericTaskId
	agent_id!:    #AgentId
	revision!:    #Count
	ok!:          bool | null
	detail!:      #Text1200 | null
	tool_result?: #ToolResult
}

// What a carrier tells the coordinator, e.g. ok: true, outcome: "done", bin_id: "9276".
// One result form per carrier skill, plus the legacy peer answer.
#CarrierReply: {
	observe:       #CarrierDone
	navigate:      #CarrierDone
	scan:          #CarrierDone
	carry:         #CarrierDone
	drop:          #CarrierDone
	report:        #CarrierDone
	inspect_stock: #CarrierDone
	collect_bin:   #CarrierDone
	deliver_bin:   #CarrierDone
	answer:        #CarrierAnswer
	unknown:       #CarrierAnswer
}

#CarrierDone: {
	_telemetry
	ok!:       bool
	robot_id!: #CarrierRobotId
	skill!:    #CarrierSkill
	outcome!:  #Outcome
	bin_id?:   #BinId
	slot?:     #SlotId
	// ok is true exactly for "done".
	if outcome == "done" {
		ok: true
	}
	if (#ProblemOutcome & outcome) != _|_ {
		ok: false
	}
}

#CarrierAnswer: #Result & {robot_id!: #CarrierRobotId}

// What went wrong. Each is a distinct condition the robot code tells apart (agent_policy.py).
#Outcome:        "done" | #ProblemOutcome | error("expected done or a problem outcome code")
#ProblemOutcome: "identity_mismatch" | "no_label" | "bin_not_found" | "blocked" | "unreachable" |
	"destination_occupied" | "tool_failed" | "superseded" | "unresolved" | "protocol_fault" |
	"internal_error"

// Common result fields, e.g. ok: true, detail: "Scanned 9276" (agent_policy.py:722-742).
#Result: {
	_telemetry
	ok!:       bool
	robot_id!: #RobotId
	skill!:    #CarrierSkill | #ArmSkill | #Reply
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
// A wheeled robot stays level, e.g. z = 0 (robot_server.py:52-60).
#BasePose: [#X, #Y, #Zero, #Zero, #Zero, #Qc, #Qc]
// The tote can be dropped on a shelf, e.g. z = 0.768.
#DropPose: [#X, #Y, #LevelM, #Zero, #Zero, #Qc, #Qc]
// A pick uses identity rotation [0, 0, 0, 1] (coordinator.py:1143).
#PickPose: [#X, #Y, #LevelM, #Zero, #Zero, #Zero, #One]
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

// Protobuf can send 0, 1 and whole counts as floats, e.g. 0.0, 1.0 and 14.0.
#Zero:  number & >=0 & <=0
#One:   number & >=1 & <=1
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
// Delivery destination, e.g. "DOCK-2" (W:747-750). Match exactly one place
// so a conflicting order reports the two destinations, not every alternative.
#Place: matchN(1, ["DOCK", "DOCK-2", "WORKCELL"])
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
// Stock check, e.g. "inspect-stock-2".
#InspectId: or([for suffix in #Rounds {"inspect-stock\(suffix)"}]) |
	error("expected inspect-stock, optionally followed by -1 through -9")
// Observation, e.g. "observe-survey-1" or "confirm-handoff".
#ObserveId: "confirm-handoff" | or([for suffix in #Rounds {"observe-survey\(suffix)"}]) |
	error("expected confirm-handoff or an observe-survey task")
// Drive to a pick, drop or survey point, e.g. "navigate-pickup".
#NavigateId: "navigate-pickup" | "navigate-place" | or([for suffix in #Rounds {"navigate-survey\(suffix)"}]) |
	error("expected navigate-pickup, navigate-place or a navigate-survey task")
// Perception identifier, e.g. "bin_green_1".
#EntityId: =~"^[A-Za-z0-9_.:-]{1,64}$"
// Traffic request number, e.g. "route-12".
#RouteId: =~"^route-[1-9][0-9]{0,3}$"
// Peer conversation, e.g. "ep1-team1-carrier-peer-1".
#ExchangeId: =~"^[A-Za-z0-9._-]{1,120}-peer-[1-9][0-9]{0,3}$"
// Rejected Data name, e.g. "/sim/robots/team1%5Fcarrier/task".
#RejectedName: =~"^/sim/robots/[A-Za-z0-9%]{1,40}/(?:task|peer|result)$"
// Definition named in a rejection, e.g. "#CarrierTask".
#MessageName: =~"^#[A-Za-z]{1,30}$"

// Human text, e.g. "Scan again." Allow tabs and newlines but no other controls.
// Require a non-space character. Each use below also limits Unicode length.
#_TextChars: "(?:[^\\p{C}]|[\\n\\t])"
#Text: string & =~"^\(#_TextChars)*[^\\p{C}\\s]\(#_TextChars)*$"
#Text400:   #Text & strings.MaxRunes(400)   // command
#Text1200:  #Text & strings.MaxRunes(1200)  // instruction or peer question
#Text4000:  #Text & strings.MaxRunes(4000)  // outcome or retry explanation
#Text20000: #Text & strings.MaxRunes(20000) // transcript entry or NACK
