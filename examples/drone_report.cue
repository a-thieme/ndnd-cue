// drone d076fff8:pipeline/platforms/aerial/fleet_agents.py, drone_agent.py.

name: "/semantic-context/drone-reports/v=1"

#Identity: {
	scanned!:   bool
	label!:     string | null
	requested!: string | null
	verified!:  bool
}

#Payload: {
	kind!:     "report"
	job_id!:   string
	drone_id!: string
	event!:    "picked_up" | "delivered" | "failed"
	detail!:   string
	identity?: #Identity
}
