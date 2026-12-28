# 🌽

Milho (corn in portuguese) is a toy dialect of Lisp written as a way to learn more about compilers.
There are implementations in [rust](https://github.com/celsobonutti/milho) and [go](https://github.com/danfragoso/milho)

## Primitives
* ### Number
```clojure
5 ;; Number
1/5 ;; Numbers can also be fractional
5/1 ;; 5/1 is the same as 5. Actually, 5 is implemented as 5/1 underneath 
(/ 1 3) ;; => 1/3, arithmetic is exact. (quot 7 2) => 3 and (rem 7 2) => 1 for whole-number division
```
Numbers are 64-bit fractions: a result that doesn't fit is an error, never a silent wrap-around.
* Boolean
```clojure
True ;; true
False ;; false
```
* String
```clojure
"Strings are written with double quotes."
"Escapes: \n \t \r \" \\ (and \a \b \f \v)" ;; processed once, when the literal is read
```
String functions never reinterpret their data: a `\` followed by `n` that came from a file or a request stays two characters.
`len`, `substring` and `index-of` count characters, not bytes.
* Nil
```clojure
Nil ;;
```
* Identitifer
```clojure
memes ;; Identifiers are defined like this. Using one that isn't defined is an error;
'memes ;; quote it to use the symbol itself as a value
<oi> ;; they can start with anything you want, except numbers
m3M3$_irados ;; after that, they can hold pretty much anything
```
* Lists
```clojure
'(2 3) ;; Lists are defined by putting anything between parenthesis.
(+ 2 3) => 5;; When you evaluate a list, it runs the first element as a function with the remaining elements as arguments.
(cons + '(2 3)) ;; We have all of your typical LISP list functions
() ;; Empty spaces evaluate to Nil, and an empty list is equal to Nil
(list 1 2 3) ;; => (1 2 3)
(map '(1 2 3) fn) (filter '(1 2 3) fn) (reduce '(1 2 3) fn init) (len '(1 2 3))
```
* Truth: only `False` and `Nil` (the empty list) are false. `0` and `""` are true.
* Error
```clojure
(make-error 404 "Not found");; Erros cannot be created out of nowhere. You can, though, create your own errors using the make-error builtin
(make-error "oops, I broke" 20);; Notice that the first argument needs to be a number, and the second, a string. Otherwise you'll get an error, but not the one you're expecting. :p
```

## Defining your things :P
* ### Variables
```clojure
(def a 5) ;; Variables are declared with the def built-in
(def things-i-like '( "memes" "basimga" "xd" )) ;; And they can hold pretty much everything ;)

(let (x 2 y 5) (sub x y)) ;; Local variables are defined like this.
=> -3 This odd positions are the identifiers, the even are the values.
(let (x 2 y (+ x 3)) y) ;; Bindings are made in order, so later ones can use earlier ones
```
`def` defines in the current scope: at the top level that's a global, inside a function (or `let`) it's a local of that call.
Every function call has its own scope, so recursion and concurrent calls never see each other's variables.
* ### Functions
```clojure
(defn      ;; functions are declared with the defn built-in
  sum      ;; its first argument is the name of your function
  ( a b )  ;; the second one is a list with the name of your parameters  
  (+ a b)  ;; and the third is your function per se
) 

(defn sub ;; You can define multi-arity functions like this.
  (( x ) (negate x)) ;; And then your function will work according to the number of parameters
  (( x +rest ) (append-list (+ x) (map negate rest))) ;; They can even be variadics
) ;; But be careful: you can only have one body per number of params, and one variadic

(fn ( x ) (* 2 x)) ;; Anonymous functions are defined like this

(defn adder (n) (fn (x) (+ x n))) ;; Functions are closures: they keep the scope they were created in
((adder 5) 1) ;; => 6
```
* ### Macros (planned, not implemented yet)
```clojure
(defmacro         ;; You can define macros with the defmacro keyword
  add             ;; Macros are just like functions, except their arguments are not evaluated
  (+rest)         ;; before the macro is expanded, and then ran
  (cons + rest)   ;; This means that this is the same as (rest1 + rest2 + rest 3 ...)
)                 ;; A function with the same body would evaluate to the list (.__add__ rest1 rest2 rest3...)

```

## Dealing with errors (planned, not implemented yet)
Today an error stops the evaluation and is reported with a call stack.
```clojure
(def res (make-error 404 "Not found"))

(if (is-error res) ;; Errors can be checked with the is-error builtin
  (print "Oops, I broke")
  (print "Oh well, I'm working")
)

(get-error-message res) ;; You can access your error's message with the get-error-message bultin
(get-error-code res) ;; Or access the code with get-error-code 
```

## Other built-ins
`str` `split` `join` `replace` `substring` `index-of` `contains` `len` `url-encode` `url-decode`,
`map-from-json` `map-get` `map-set` `map-delete` `map-keys`, `< > <= >=` (numbers or strings, chained),
`getenv` `read` `exec` `import` `exit` `timestamp` `sleep`, `random-token` `hmac-sha256` `secure-equal`,
`http-fetch` `geoip-lookup` and the HTTP server in `core/http.milho`. `(symbols)` lists what is defined.
