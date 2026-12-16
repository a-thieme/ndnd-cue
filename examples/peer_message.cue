// main 0e8d152a:pipeline/platforms/warehouse/episode.py:1021-1091, scout.py:252-267, manipulator.py:173-188.

name: "/semantic-context/peer-messages/v=1"

#JobContext: {
	mission_id?:  string
	revision?:    number
	command?:     string
	order?:       {...} | null
	destination?: string
	traffic_request?: {...}
}

#PeerMessage: {
	from!:       string
	text!:       string
	exchange_id!: string
	mission_id!:  string | null
	job_context?: #JobContext
}

#Payload: {
	peer_message!: #PeerMessage
}
