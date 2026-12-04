// Package meter counts the bytes that cross net.Conns: a Counter wraps
// each conn a dialer returns and adds what it reads and writes, and keeps
// how many conns are open. A Set holds counters by key, such as a rule or
// an upstream, so a window can sample them.
//
// Counting is a few atomic adds per Read or Write. A nil Counter counts
// nothing and leaves conns unwrapped, so metering is opt-in; a Set can be
// switched off, and its counters then leave new conns unwrapped too.
package meter
