package lyrics

import (
	"testing"

	"ytmusic/internal/metadata"
)

// Shapes copied from real tags written by another tagger, with the lyrics replaced.
func TestRepairEmbedded(t *testing.T) {
	tests := []struct {
		name        string
		text, title string
		want        string
		wantChanged bool
	}{
		{
			name:        "description cut at Read More",
			text:        "186 ContributorsTranslationsРусскийPortuguêsFrançaisAs the World Turns LyricsThe title of this song is a reference to a soap opera… Read More\u00a0[Chorus]\nline one\nline two",
			title:       "As the World Turns",
			want:        "[Chorus]\nline one\nline two",
			wantChanged: true,
		},
		{
			name:        "description glued to the first section",
			text:        "201 ContributorsTranslationsPortuguêsEnglishBad Meets Evil LyricsThe name of this song went to the duo.[Produced by Jeff Bass]\n\n[Intro: Cowboy]\nline one",
			title:       "Bad Meets Evil",
			want:        "[Produced by Jeff Bass]\n\n[Intro: Cowboy]\nline one",
			wantChanged: true,
		},
		{
			name:        "description of two paragraphs",
			text:        "52 ContributorsYou’re Never Over LyricsAn ode to a friend.\n\nThis song samples another one.[Chorus]\nline one\nline two",
			title:       "You’re Never Over",
			want:        "[Chorus]\nline one\nline two",
			wantChanged: true,
		},
		{
			name:        "lyrics right after the header",
			text:        "40 ContributorsCurtains Close (Skit) Lyrics[Footsteps]\n\n[Spoken]\nline one",
			title:       "Curtains Close",
			want:        "[Footsteps]\n\n[Spoken]\nline one",
			wantChanged: true,
		},
		{
			name:        "no description, a later section glued to a line",
			text:        "9 ContributorsSong Lyrics[Verse 1]\nline one[Chorus]\nline two",
			title:       "Song",
			want:        "[Verse 1]\nline one[Chorus]\nline two",
			wantChanged: true,
		},
		{
			name:        "lowercase title after the translations",
			text:        "80 ContributorsTranslationsEspañolbad guy Lyrics[Intro]\nline one",
			title:       "bad guy",
			want:        "[Intro]\nline one",
			wantChanged: true,
		},
		{
			name:        "Lyrics in the song's title",
			text:        "15 ContributorsLove Lyrics Lyrics[Verse]\nline one",
			title:       "Love Lyrics",
			want:        "[Verse]\nline one",
			wantChanged: true,
		},
		{
			name:        "an inline bracket is not a section",
			text:        "9 ContributorsDoomsday Lyricsline one [?] still line one\nline two",
			title:       "Doomsday",
			want:        "line one [?] still line one\nline two",
			wantChanged: true,
		},
		{
			name:        "ads and the trailing Embed",
			text:        "12 ContributorsSong Lyrics[Verse]\nline one\nYou might also likeline two\nSee Eminem LiveGet tickets as low as $45line three12Embed",
			title:       "Song",
			want:        "[Verse]\nline one\nline two\nline three",
			wantChanged: true,
		},
		{
			name:        "instrumental note",
			text:        "8 ContributorsBusiness (Instrumental) LyricsThis song is an instrumental1Embed",
			title:       "Business - Instrumental",
			want:        "",
			wantChanged: true,
		},
		{
			name:        "instrumental note after a description of two paragraphs",
			text:        "20 ContributorsForeword Lyrics“Foreword” opens the album.\n\nThe track doesn’t contain any… Read More\u00a0This song is an instrumental2Embed",
			title:       "Foreword",
			want:        "",
			wantChanged: true,
		},
		{
			name:        "Italian page heading",
			text:        "33 ContributorsDeath USB Lyrics[Testo di \"Death USB\"]\n\n[Intro]\nline one",
			title:       "Death USB",
			want:        "[Intro]\nline one",
			wantChanged: true,
		},
		{
			name:        "another song whose title ends with the file's",
			text:        "151 ContributorsTranslationsРусскийFavorite Bitch LyricsOn this song… Read More\u00a0[Intro]\nline one",
			title:       "Bitch",
			want:        "",
			wantChanged: true,
		},
		{
			name:        "another song naming the file's title in brackets",
			text:        "300 ContributorsTranslationsEnglishNederlands中文KurdîDeutschPremonition (Intro) Lyrics[Intro]\nline one",
			title:       "Intro",
			want:        "",
			wantChanged: true,
		},
		{
			name:        "a single contributor",
			text:        "1 ContributorHey Mama (Noodles Remix) Lyrics[Intro]\nline one",
			title:       "Hey Mama (Noodles remix)",
			want:        "[Intro]\nline one",
			wantChanged: true,
		},
		{
			name:        "a single contributor and a title starting with s",
			text:        "1 Contributorsorry Lyrics[Verse]\nline one",
			title:       "sorry",
			want:        "[Verse]\nline one",
			wantChanged: true,
		},
		{
			name:        "a single contributor written in the plural",
			text:        "1 Contributors Song Lyrics[Verse]\nline one",
			title:       "Song",
			want:        "[Verse]\nline one",
			wantChanged: true,
		},
		{
			name:        "a radio edit sings the page's song",
			text:        "40 ContributorsTranslationsEspañolBad LyricsA description… Read More\u00a0[Verse 1]\nline one",
			title:       "Bad (radio edit)",
			want:        "[Verse 1]\nline one",
			wantChanged: true,
		},
		{
			name:        "the sung song's page on an instrumental",
			text:        "12 ContributorsBusiness Lyrics[Verse 1]\nline one",
			title:       "Business (instrumental)",
			want:        "",
			wantChanged: true,
		},
		{
			name:        "translation titles glued before the song's",
			text:        "500 ContributorsTranslationsفارسیEminem - Survival (Türkçe Çeviri)РусскийSurvival Lyrics[Intro]\nline one",
			title:       "Survival",
			want:        "[Intro]\nline one",
			wantChanged: true,
		},
		{
			name:        "a censored title is still the song",
			text:        "70 ContributorsJust Don’t Give a F**k (A Cappella) Lyrics[Verse 1]\nline one",
			title:       "Just Don’t Give a Fuck (a cappella)",
			want:        "[Verse 1]\nline one",
			wantChanged: true,
		},
		{
			name:        "no title in the file: cleaned, not checked",
			text:        "9 ContributorsWhatever Lyrics[Intro]\nline one",
			want:        "[Intro]\nline one",
			wantChanged: true,
		},
		{
			name: "not from Genius",
			text: "line one\nline two",
			want: "line one\nline two",
		},
		{
			name: "header without the title part",
			text: "5 Contributors",
			want: "5 Contributors",
		},
		{
			name:        "blank",
			text:        " \n ",
			want:        "",
			wantChanged: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed := RepairEmbedded(tt.text, tt.title, metadata.SameLyrics)
			if got != tt.want || changed != tt.wantChanged {
				t.Errorf("got %q changed %v, want %q changed %v", got, changed, tt.want, tt.wantChanged)
			}
		})
	}
}
