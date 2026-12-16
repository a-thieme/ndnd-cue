// drone d076fff8:pipeline/platforms/aerial/fleet_agents.py, drone_agent.py, pipeline/platforms/warehouse/coordinator.py.

name: "/semantic-context/drones/v=1"

#Position: [number, number, number]

#Place: {
	place!:    string
	position!: #Position
	approach?: #Position | null
}

#Destination: {
	position!: #Position
	address?:  string | null
}

#Airlift: {
	kind!:        "airlift"
	job_id!:      string
	pickup!:      #Place
	destination!: #Destination
	description!: string | null
	bin_id!:      string | null
	requested_as!: string | null
	cruise_m?:    number
	departures?:  [...number]
}

#Ferry: {
	kind!:        "ferry"
	job_id!:      string
	home!:        #Position | []
	destination!: #Destination
	cruise_m?:    number
	departures?:  [...number]
}

#Payload: #Airlift | #Ferry
