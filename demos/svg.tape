# SVG preview walkthrough for docs/assets/svg-preview.gif. Run through `just demo-svg`.
# VHS's terminal does not draw Kitty graphics, so this records --renderer=cells:
# pictures appear as color cells, not native images.
Output docs/assets/svg-preview.gif

Require peep

Set Shell bash
Set FontSize 12
Set Width 1000
Set Height 620
Set Padding 16
Set Framerate 4
Set TypingSpeed 20ms
Set PlaybackSpeed 0.6

Hide
Type `source tmp/svg-demo.env && cd "$HOME/night-shift/source" && clear`
Enter
Type "peep --renderer=cells cover.svg"
Enter
Sleep 3s
Show
Sleep 3s
Type "R"
Sleep 3s
Type "R"
Sleep 2.5s
Type "j"
Sleep 2.5s
Type "R"
Sleep 2s
Hide
Type "q"
