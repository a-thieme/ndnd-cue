// drone d076fff8:pipeline/platforms/aerial/fleet_agents.py:19-21,244-256,343-374; tests/aerial/aerial_a2a_handoff_check.py:210-213.

name: "/semantic-context/airlift-requests/v=1"

// Fixture placeholders use strings for coordinates.
#Coordinate: number | string
#Position: [#Coordinate, #Coordinate, #Coordinate]

#Pickup: {
	place!:    string
	position!: #Position
	approach?: #Position | null
}

#Destination: {
	position!: #Position
	address?:  string | null
}

#Payload: {
	kind!:         "airlift_request"
	bin_id!:       string
	description!:  string
	pickup!:       #Pickup
	destination!:  #Destination
	reply_to!:     string
	mission_id?:   string | null
	requested_as?: string | null
}
