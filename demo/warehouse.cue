name: "/semantic-context/robots/v=1"

#Payload: {
	task_id:  string & !=""
	skill:    "deliver_bin"
	order:    {bin_id: string & !="", to: string & !=""}
	revision: *0 | (int & >=0)
}
