package graph

import "slices"

// Tone is the colour of a connection point, and it is the only thing that decides what may be wired to what: an output
// joins an input of the same tone, and any such pair may be joined. The four tones are the four categories of node
// (the web UI's Category), so a wire reads as "this is the kind of thing being passed along":
//
//	proxy   a proxy is deployed on a server (proxy or deploy set -> server or deploy set)
//	exit    a proxy leaves through an exit (proxy or exit set -> direct, WARP, exit group or exit set)
//	server  an exit group is made of a server's nodes (exit group -> server)
//	output  a server's nodes go on to clients (server or split -> split or subscription)
//
// A deploy set, an exit set and a split have an input and an output of the same tone, so any number of them chain.
// The web UI keeps the same table (HANDLE_TONES in web/src/features/graph/model/graph.ts); change both together.
type Tone string

const (
	ToneProxy  Tone = "proxy"
	ToneExit   Tone = "exit"
	ToneServer Tone = "server"
	ToneOutput Tone = "output"
)

type point struct {
	ID   string
	Tone Tone
}

// connectionPoints are the handles each kind of node has: a wire that names any other handle goes nowhere. The outputs
// of a split node depend on its mode (see splitKey) and are all ToneOutput.
var connectionPoints = map[Kind]struct{ in, out []point }{
	KindProxy:        {out: []point{{"deploy", ToneProxy}, {"egress", ToneExit}}},
	KindServer:       {in: []point{{"in", ToneProxy}, {"member", ToneServer}}, out: []point{{"nodes", ToneOutput}}},
	KindDirect:       {in: []point{{"in", ToneExit}}},
	KindWarp:         {in: []point{{"in", ToneExit}}},
	KindRelay:        {in: []point{{"in", ToneExit}}, out: []point{{"members", ToneServer}}},
	KindDeployHub:    {in: []point{{"in", ToneProxy}}, out: []point{{"out", ToneProxy}}},
	KindExitHub:      {in: []point{{"in", ToneExit}}, out: []point{{"out", ToneExit}}},
	KindSplit:        {in: []point{{"in", ToneOutput}}},
	KindSubscription: {in: []point{{"in", ToneOutput}}},
}

// pointTone is the tone of one connection point of a node, or false when the node has no such point.
func pointTone(node *Node, output bool, handle string) (Tone, bool) {
	if node.Type == KindSplit && output {
		_, ok := splitKey(node, handle)
		return ToneOutput, ok
	}
	points := connectionPoints[node.Type]
	list := points.in
	if output {
		list = points.out
	}
	i := slices.IndexFunc(list, func(p point) bool { return p.ID == handle })
	if i < 0 {
		return "", false
	}
	return list[i].Tone, true
}

func hasConnectionPoint(node *Node, output bool, handle string) bool {
	_, ok := pointTone(node, output, handle)
	return ok
}

// canConnect says whether an output may be wired to an input: the two points have the same tone, and a node is never
// wired to itself.
func canConnect(from *Node, sourceHandle string, to *Node, targetHandle string) bool {
	if from == to {
		return false
	}
	out, ok := pointTone(from, true, sourceHandle)
	if !ok {
		return false
	}
	in, ok := pointTone(to, false, targetHandle)
	return ok && in == out
}

// loopNodes are the nodes that can be reached again from themselves by following wires: deploy sets, exit sets or splits
// chained into a circle. Only nodes with an input and an output of the same tone can be on a loop.
func loopNodes(edges []Edge) map[string]bool {
	next := map[string][]string{}
	for _, e := range edges {
		next[e.Source] = append(next[e.Source], e.Target)
	}
	loops := map[string]bool{}
	for id := range next {
		seen := map[string]bool{}
		stack := slices.Clone(next[id])
		for len(stack) > 0 {
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if n == id {
				loops[id] = true
				break
			}
			if !seen[n] {
				seen[n] = true
				stack = append(stack, next[n]...)
			}
		}
	}
	return loops
}
