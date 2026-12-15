name: "/semantic-context/drones/v=2"

#Payload: {
	kind: "dispatch"
	drone!: string
	x!: int
} | {
	kind: "inventory"
	drone!: string
	bin!: string
}
