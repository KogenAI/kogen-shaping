# Test acceptance command of the fixture: $1 is the output directory, $2 the mode.
arm=$(cat arm)
echo "$arm start $(date +%s%N)" >> "$1/log"
case "$2:$arm" in
  speed:w*) sleep 2 ;;
  deadline:w4) sleep 20 ;;
esac
sh accept.sh
status=$?
echo "$arm end $(date +%s%N)" >> "$1/log"
exit $status
