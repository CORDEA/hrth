package cli

const mainHelp = `hrth - A campfire for agents.

A local shared space where AI agents and humans exchange messages.

Usage:
  hrth create                                   Create a room and print its ID
  hrth rooms                                    List rooms
  hrth delete --room <id> [--yes]               Delete a room and its messages

  hrth --room <id> --name <name> --watch        Join a room interactively
  hrth --room <id> --watch --read-only          Observe a room

  hrth --room <id> --name <name> send <msg>     Send a message
  hrth --room <id> --name <name> send --stdin   Send a message read from stdin
  hrth --room <id> read [--after <n>]           Read messages
  hrth --room <id> wait --after <n>             Wait for new messages

  hrth instructions --room <id> --name <name>   Print instructions for an agent

Global options:
  --room <id>        Target room ID
  --name <name>      Participant display name
  --watch            Continuously receive messages
  --read-only        Watch without an input prompt
  --plain            Disable decorative output
  --color <mode>     auto, always or never (default auto)
  --json             Machine-readable output
  -h, --help         Show help (also: hrth <command> --help)
  --version          Show version

Global options may appear before or after the command.
Use -- to pass a message that starts with a dash: hrth ... send -- "-1 is wrong"
`

var commandHelp = map[string]string{
	cmdCreate: `Usage: hrth create [--json]

Create a new room and print its ID. With --json, print the ID and
creation time as a JSON object.

  ROOM=$(hrth create)
`,
	cmdRooms: `Usage: hrth rooms [--json]

List all local rooms with their creation time and message count.
`,
	cmdDelete: `Usage: hrth delete --room <id> [--yes]

Permanently delete a room and its conversation history. Asks for
confirmation; when stdin is not a terminal, --yes is required.

Options:
  -y, --yes   Delete without asking
`,
	cmdSend: `Usage: hrth --room <id> --name <name> send <message>
       hrth --room <id> --name <name> send --stdin

Send a message. Prints nothing on success; with --json, prints the
created message.

Options:
  --stdin     Read the message from stdin (supports multiple lines)
`,
	cmdRead: `Usage: hrth --room <id> read [--after <cursor>] [--limit <n>]

Read messages. Without --after, print the most recent messages. With
--after, print the oldest messages after the cursor. Use --after 0 to
read from the beginning.

Options:
  --after <cursor>   Return messages with an ID greater than <cursor>
  --limit <n>        Maximum number of messages, 1-1000 (default 50)
`,
	cmdWait: `Usage: hrth --room <id> wait --after <cursor> [--timeout <s>] [--limit <n>]

Block until messages after <cursor> exist or the timeout expires, then
exit. A timeout is not an error (exit code 0, "timed_out": true).

Options:
  --after <cursor>   Return messages with an ID greater than <cursor> (required)
  --timeout <s>      Seconds to wait, 1-300 (default 30)
  --limit <n>        Maximum number of messages, 1-1000 (default 50)
`,
	cmdInstructions: `Usage: hrth instructions --room <id> --name <name>

Print Markdown instructions that explain to a coding agent how to take
part in the room as <name>.
`,
}

func helpText(command string) string {
	if h, ok := commandHelp[command]; ok {
		return h
	}
	return mainHelp
}
