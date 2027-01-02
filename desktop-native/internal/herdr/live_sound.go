package herdr

// The remote screen's sound: what that computer plays, heard here. It
// comes as an Opus track beside the video (rtc_sound.go decodes it) and
// plays through the app's mixer. The output is open only while there is
// something to hear: a computer playing nothing still sends silence, and a
// player on it would keep this one's speakers awake and pull a pair of
// headphones over from the phone.

import (
	"sync"
	"time"
)

var screenPace = soundPace{
	rate:  SlOpusRate,
	pre:   SlOpusRate * 60 / 1000,
	ahead: SlOpusRate * 110 / 1000, // the mixer holds 40 of it
	dry:   SlOpusRate * 45 / 1000,
	max:   SlOpusRate * 300 / 1000,
	keep:  SlOpusRate * 120 / 1000,
}

const (
	// soundQuiet is the loudest sample still taken for silence (-80 dB).
	soundQuiet = 1e-4
	// soundRest: this long silent, the output closes until the next sound.
	soundRest = 10 * time.Second
)

// liveSound is one stream's sound, over however many connections it takes.
type liveSound struct {
	// came is told that the host sends sound, once.
	came func()

	mu     sync.Mutex
	told   bool
	muted  bool
	volume float64
}

func newLiveSound(came func()) *liveSound { return &liveSound{came: came, volume: 1} }

func (s *liveSound) setVolume(v float64) {
	s.mu.Lock()
	s.volume = v
	s.mu.Unlock()
}

// gain is what its samples are played at.
func (s *liveSound) gain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return soundGain(s.volume)
}

// soundGain is the gain of volume v, 0 to 1 as a slider has it. Loudness is
// heard by ratios: played at v itself, a slider's lower half would do
// nearly everything.
func soundGain(v float64) float64 {
	v = min(1, max(0, v))
	return v * v
}

func (s *liveSound) setMuted(m bool) {
	s.mu.Lock()
	s.muted = m
	s.mu.Unlock()
}

func (s *liveSound) isMuted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.muted
}

// arrived: a packet of sound is here.
func (s *liveSound) arrived() {
	s.mu.Lock()
	first := !s.told
	s.told = true
	s.mu.Unlock()
	if first && s.came != nil {
		s.came()
	}
}

// soundPlay plays one connection's samples. Only its reader touches it.
type soundPlay struct {
	q     *remoteAudio
	stop  func()
	turn  func(gain float64)
	gain  float64
	quiet int // frames of silence since the last sound
}

// push plays interleaved stereo samples at gain, or rests while they are
// silence.
func (p *soundPlay) push(s []float32, gain float64) {
	if loud(s) {
		p.quiet = 0
	} else {
		p.quiet += len(s) / 2
	}
	if p.q == nil {
		if p.quiet > 0 {
			return
		}
		p.q = newPacedAudio(screenPace)
		p.q.push(s)
		p.turn, p.stop = remoteAudioOut(p.q)
		p.gain = 1
		p.at(gain)
		return
	}
	if p.quiet > int(soundRest/time.Second)*screenPace.rate {
		p.end()
		return
	}
	p.at(gain)
	p.q.push(s)
}

// at has what is played heard at gain.
func (p *soundPlay) at(gain float64) {
	if gain != p.gain && p.turn != nil {
		p.turn(gain)
	}
	p.gain = gain
}

// end stops playing; the next sound starts it again.
func (p *soundPlay) end() {
	if p.q == nil {
		return
	}
	if p.stop != nil {
		p.stop()
	}
	_ = p.q.Close()
	p.q, p.stop, p.turn, p.quiet = nil, nil, nil, 0
}

func loud(s []float32) bool {
	for _, v := range s {
		if v > soundQuiet || v < -soundQuiet {
			return true
		}
	}
	return false
}
