name: "/semantic-context/robots/v=1"

#Payload: {
	kind: "command"
	mode: *"safe" | string
	target!: string
	speed?: int
	tag?: *"default" | string
	waypoints?: [...{
		note: "wp"
		x!: int
	}]
	nested?: {
		note: "n"
		value!: int
	}
}
